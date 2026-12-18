import AVFoundation

/// Microphone capture with `AVAudioEngine`.
/// Each recording goes to two places at the same time:
/// 16 kHz mono PCM16 chunks for the WebSocket stream, and a local m4a file for the upload fallback.
final class AudioCapture: @unchecked Sendable {
    enum CaptureError: Error { case noInput }

    /// Receives PCM16 chunks of about 50 ms on the audio thread. Set with each `start`.
    private var onPCM: ((Data) -> Void)?
    /// Called on the main queue when a call, Siri or a route change stops the capture. Set with each `start`.
    private var onInterruption: (() -> Void)?

    private let queue = DispatchQueue(label: "app.landline.voice.capture", qos: .userInteractive)
    private let lock = NSLock()
    private var engine: AVAudioEngine?
    private var engineIsStale = false
    private var converter: AVAudioConverter?
    private var file: AVAudioFile?
    private var chunk = Data()
    private var peak: Float = 0
    /// `running` belongs to the capture queue. `capturing` and the converter, file and chunk belong to `stateLock`,
    /// because the tap block runs on an audio thread.
    private var running = false
    private var capturing = false
    private let stateLock = NSLock()
    private var observers: [NSObjectProtocol] = []
    #if DEBUG && targetEnvironment(simulator)
    private var simAudioTask: Task<Void, Never>?
    #endif

    private static let chunkBytes = 1600
    private let target = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: 16_000, channels: 1, interleaved: false)!

    init() {
        let center = NotificationCenter.default
        observers.append(center.addObserver(forName: AVAudioSession.interruptionNotification, object: nil, queue: nil) { [weak self] note in
            let raw = note.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt
            if raw == AVAudioSession.InterruptionType.began.rawValue { self?.interrupted() }
        })
        observers.append(center.addObserver(forName: .AVAudioEngineConfigurationChange, object: nil, queue: nil) { [weak self] _ in
            self?.interrupted()
        })
    }

    deinit { observers.forEach(NotificationCenter.default.removeObserver) }

    // MARK: Permission

    static var permission: AVAudioApplication.recordPermission { AVAudioApplication.shared.recordPermission }

    static func requestPermission() async -> Bool {
        await AVAudioApplication.requestRecordPermission()
    }

    // MARK: Lifecycle

    /// Sets the session category and builds the engine, so that touch down only has to start it.
    /// The session is not activated here: audio from other apps continues until the user talks.
    func prewarm() {
        guard Self.permission == .granted else { return }
        queue.async {
            guard !self.running else { return }
            try? self.configureSession()
            if self.engine == nil || self.engineIsStale { self.makeEngine() }
        }
    }

    /// Starts capture. Throws when there is no input or the engine does not start.
    func start(recordingTo url: URL, onPCM: @escaping (Data) -> Void, onInterruption: @escaping () -> Void) async throws {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            queue.async {
                do {
                    self.onInterruption = onInterruption
                    try self.startLocked(url: url, onPCM: onPCM)
                    continuation.resume()
                } catch {
                    self.teardown(deactivate: true)
                    continuation.resume(throwing: error)
                }
            }
        }
    }

    /// Stops capture, sends the last PCM chunk and closes the file.
    func stop() async {
        await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
            queue.async {
                self.teardown(deactivate: true)
                continuation.resume()
            }
        }
    }

    /// The highest input level since the last call, from 0 to 1. Sampled at 12 Hz by the meter.
    func takeLevel() -> Float {
        lock.lock()
        defer { lock.unlock() }
        let value = peak
        peak = 0
        return value
    }

    // MARK: Capture queue

    private func configureSession() throws {
        let session = AVAudioSession.sharedInstance()
        #if compiler(>=6.2)
        let btOption: AVAudioSession.CategoryOptions = .allowBluetoothHFP
        #else
        let btOption: AVAudioSession.CategoryOptions = .allowBluetooth
        #endif
        try session.setCategory(.record, mode: .default, options: [btOption])
        try? session.setAllowHapticsAndSystemSoundsDuringRecording(true)
    }

    private func makeEngine() {
        let fresh = AVAudioEngine()
        _ = fresh.inputNode
        fresh.prepare()
        engine = fresh
        engineIsStale = false
    }

    private func startLocked(url: URL, onPCM handler: @escaping (Data) -> Void) throws {
        guard !running else { return }
        #if DEBUG && targetEnvironment(simulator)
        if let path = UserDefaults.standard.string(forKey: "LLTestAudio"),
           !path.isEmpty,
           FileManager.default.fileExists(atPath: path) {
            let inputURL = URL(fileURLWithPath: path)
            let srcFile = try AVAudioFile(forReading: inputURL)
            let settings: [String: Any] = [
                AVFormatIDKey: kAudioFormatMPEG4AAC,
                AVSampleRateKey: 16_000,
                AVNumberOfChannelsKey: 1,
                AVEncoderAudioQualityKey: AVAudioQuality.medium.rawValue,
            ]
            let newFile = try AVAudioFile(forWriting: url, settings: settings, commonFormat: .pcmFormatFloat32, interleaved: false)
            stateLock.lock()
            onPCM = handler
            file = newFile
            converter = nil
            chunk.removeAll(keepingCapacity: true)
            capturing = true
            stateLock.unlock()
            running = true

            let fmt = srcFile.processingFormat
            let framesPerStep = AVAudioFrameCount(max(1, Int(fmt.sampleRate * 0.05)))
            simAudioTask?.cancel()
            simAudioTask = Task.detached(priority: .userInitiated) { [weak self] in
                while !Task.isCancelled {
                    guard let self else { break }
                    guard let buf = AVAudioPCMBuffer(pcmFormat: fmt, frameCapacity: framesPerStep) else { break }
                    do {
                        try srcFile.read(into: buf, frameCount: framesPerStep)
                    } catch {
                        break
                    }
                    if buf.frameLength == 0 {
                        // Feed gentle silence after clip ends until the user taps Route.
                        if let silence = AVAudioPCMBuffer(pcmFormat: fmt, frameCapacity: framesPerStep) {
                            silence.frameLength = framesPerStep
                            self.process(silence)
                        }
                    } else {
                        self.process(buf)
                    }
                    try? await Task.sleep(for: .milliseconds(50))
                }
            }
            return
        }
        #endif
        try configureSession()
        try AVAudioSession.sharedInstance().setActive(true, options: [])
        if engine == nil || engineIsStale { makeEngine() }
        guard let engine else { throw CaptureError.noInput }

        var input = engine.inputNode
        var format = input.outputFormat(forBus: 0)
        let hardwareRate = AVAudioSession.sharedInstance().sampleRate
        if format.sampleRate <= 0 || (hardwareRate > 0 && abs(format.sampleRate - hardwareRate) > 1) {
            // The route changed after prewarm. A new engine reads the current hardware format.
            makeEngine()
            guard let rebuilt = self.engine else { throw CaptureError.noInput }
            input = rebuilt.inputNode
            format = input.outputFormat(forBus: 0)
        }
        guard format.sampleRate > 0, format.channelCount > 0, let active = self.engine else { throw CaptureError.noInput }

        let settings: [String: Any] = [
            AVFormatIDKey: kAudioFormatMPEG4AAC,
            AVSampleRateKey: 16_000,
            AVNumberOfChannelsKey: 1,
            AVEncoderAudioQualityKey: AVAudioQuality.medium.rawValue,
        ]
        // Local m4a is an offline fallback; if file creation is ever blocked while locked, live PCM streaming still runs.
        let newFile = try? AVAudioFile(forWriting: url, settings: settings, commonFormat: .pcmFormatFloat32, interleaved: false)
        stateLock.lock()
        onPCM = handler
        file = newFile
        converter = nil
        chunk.removeAll(keepingCapacity: true)
        capturing = true
        stateLock.unlock()

        input.removeTap(onBus: 0)
        input.installTap(onBus: 0, bufferSize: 1024, format: format) { [weak self] buffer, _ in
            self?.process(buffer)
        }
        active.prepare()
        try active.start()
        running = true
    }

    /// Runs on the audio tap thread.
    private func process(_ buffer: AVAudioPCMBuffer) {
        stateLock.lock()
        defer { stateLock.unlock() }
        guard capturing, buffer.frameLength > 0 else { return }
        if converter == nil || converter?.inputFormat != buffer.format {
            converter = AVAudioConverter(from: buffer.format, to: target)
        }
        guard let converter else { return }
        let ratio = target.sampleRate / buffer.format.sampleRate
        let capacity = AVAudioFrameCount(Double(buffer.frameLength) * ratio) + 64
        guard let out = AVAudioPCMBuffer(pcmFormat: target, frameCapacity: capacity) else { return }

        var consumed = false
        var conversionError: NSError?
        converter.convert(to: out, error: &conversionError) { _, status in
            if consumed {
                status.pointee = .noDataNow
                return nil
            }
            consumed = true
            status.pointee = .haveData
            return buffer
        }
        guard conversionError == nil, out.frameLength > 0, let samples = out.floatChannelData?[0] else { return }
        let count = Int(out.frameLength)

        try? file?.write(from: out)

        var sum: Float = 0
        var pcm = [Int16](repeating: 0, count: count)
        for i in 0..<count {
            let s = max(-1, min(1, samples[i]))
            sum += s * s
            pcm[i] = Int16(s * 32767)
        }
        let rms = (sum / Float(count)).squareRoot()
        let db = 20 * log10(max(rms, 0.000_01))
        let level = max(0, min(1, (db + 52) / 46))
        lock.lock()
        peak = max(peak, level)
        lock.unlock()

        pcm.withUnsafeBufferPointer { chunk.append(Data(buffer: $0)) }
        while chunk.count >= Self.chunkBytes {
            onPCM?(chunk.prefix(Self.chunkBytes))
            chunk.removeFirst(Self.chunkBytes)
        }
    }

    private func teardown(deactivate: Bool) {
        #if DEBUG && targetEnvironment(simulator)
        simAudioTask?.cancel()
        simAudioTask = nil
        #endif
        let wasRunning = running
        running = false
        stateLock.lock()
        let wasCapturing = capturing
        capturing = false
        let rest = chunk
        let handler = onPCM
        onPCM = nil
        chunk.removeAll(keepingCapacity: true)
        file = nil
        converter = nil
        stateLock.unlock()
        if let engine {
            engine.inputNode.removeTap(onBus: 0)
            if engine.isRunning { engine.stop() }
        }
        if wasCapturing, !rest.isEmpty { handler?(rest) }
        if wasRunning || wasCapturing, deactivate {
            try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
        }
    }

    private func interrupted() {
        queue.async {
            self.engineIsStale = true
            guard self.running else { return }
            let handler = self.onInterruption
            self.teardown(deactivate: false)
            DispatchQueue.main.async { handler?() }
        }
    }
}
