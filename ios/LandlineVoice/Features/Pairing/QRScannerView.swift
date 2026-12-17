import SwiftUI
import AVFoundation

/// Live camera viewfinder that reports QR payloads. It replaces the scan tile in place.
struct QRScannerView: UIViewRepresentable {
    let onPayload: (String) -> Void

    func makeCoordinator() -> Coordinator { Coordinator(onPayload: onPayload) }

    func makeUIView(context: Context) -> PreviewView {
        let view = PreviewView()
        view.previewLayer.videoGravity = .resizeAspectFill
        context.coordinator.start(on: view)
        return view
    }

    func updateUIView(_ uiView: PreviewView, context: Context) {
        context.coordinator.onPayload = onPayload
    }

    static func dismantleUIView(_ uiView: PreviewView, coordinator: Coordinator) {
        coordinator.stop()
    }

    final class PreviewView: UIView {
        override class var layerClass: AnyClass { AVCaptureVideoPreviewLayer.self }
        var previewLayer: AVCaptureVideoPreviewLayer { layer as! AVCaptureVideoPreviewLayer }
    }

    final class Coordinator: NSObject, AVCaptureMetadataOutputObjectsDelegate {
        var onPayload: (String) -> Void
        private let session = AVCaptureSession()
        private let queue = DispatchQueue(label: "app.landline.voice.qr")
        private var lastPayload = ""
        private var lastTime = Date.distantPast

        init(onPayload: @escaping (String) -> Void) { self.onPayload = onPayload }

        func start(on view: PreviewView) {
            view.previewLayer.session = session
            queue.async { [session] in
                guard let device = AVCaptureDevice.default(for: .video),
                      let input = try? AVCaptureDeviceInput(device: device),
                      session.canAddInput(input) else { return }
                session.beginConfiguration()
                session.addInput(input)
                let output = AVCaptureMetadataOutput()
                if session.canAddOutput(output) {
                    session.addOutput(output)
                    output.setMetadataObjectsDelegate(self, queue: .main)
                    if output.availableMetadataObjectTypes.contains(.qr) {
                        output.metadataObjectTypes = [.qr]
                    }
                }
                session.commitConfiguration()
                session.startRunning()
            }
        }

        func stop() {
            queue.async { [session] in
                if session.isRunning { session.stopRunning() }
            }
        }

        func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput metadataObjects: [AVMetadataObject], from connection: AVCaptureConnection) {
            guard let code = metadataObjects.first as? AVMetadataMachineReadableCodeObject,
                  code.type == .qr, let payload = code.stringValue else { return }
            // The same code is reported many times each second. Send it one time each 2 s.
            let now = Date()
            if payload == lastPayload, now.timeIntervalSince(lastTime) < 2 { return }
            lastPayload = payload
            lastTime = now
            onPayload(payload)
        }
    }
}
