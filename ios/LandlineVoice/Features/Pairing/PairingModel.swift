import SwiftUI
import Observation
import UIKit

@MainActor
@Observable
final class PairingModel {
    enum Reach: Equatable {
        case empty
        case checking
        case reachable(URL)
        case failed(LandlineError)
    }

    var server = "" {
        didSet { if server != oldValue { scheduleCheck() } }
    }
    var code = "" {
        didSet { if code != oldValue { pairError = nil } }
    }
    private(set) var reach: Reach = .empty
    private(set) var isPairing = false
    var pairError: LandlineError?
    var cameraError: LandlineError?

    @ObservationIgnored private var checkTask: Task<Void, Never>?

    var canPair: Bool {
        if case .reachable = reach { return code.count == 6 && !isPairing }
        return false
    }

    var reachError: LandlineError? {
        if case .failed(let error) = reach { return error }
        return nil
    }

    /// The check runs 400 ms after the last key.
    private func scheduleCheck() {
        checkTask?.cancel()
        pairError = nil
        let text = server.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, text != "https://", text != "http://" else {
            reach = .empty
            return
        }
        reach = .checking
        checkTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(400))
            guard !Task.isCancelled else { return }
            await self?.check()
        }
    }

    @discardableResult
    private func check() async -> URL? {
        let text = server
        switch LandlineClient.normalize(text) {
        case .failure(let error):
            reach = .failed(error)
            return nil
        case .success(let url):
            reach = .checking
            let ok = await LandlineClient.probe(url)
            guard text == server, !Task.isCancelled else { return nil }
            reach = ok ? .reachable(url) : .failed(.notReachable)
            return ok ? url : nil
        }
    }

    func pair(into appState: AppState) async {
        guard case .reachable(let url) = reach, code.count == 6, !isPairing else { return }
        isPairing = true
        pairError = nil
        defer { isPairing = false }
        do {
            let name = UIDevice.current.name
            let response = try await LandlineClient.pair(server: url, code: code, deviceName: name)
            // The address that answered is the address this device keeps.
            let pairing = Pairing(serverURL: url, token: response.token, agentId: response.agentId, deviceName: response.deviceName ?? name)
            Haptics.shared.routed()
            appState.completePairing(pairing)
        } catch let error as LandlineError {
            pairError = error == .offline ? .notReachable : error
            if error == .codeInvalid || error == .codeExpired { code = "" ; pairError = error }
            Haptics.shared.failed()
        } catch {
            pairError = .notReachable
            Haptics.shared.failed()
        }
    }

    /// A QR code or a pairing link fills both fields and pairs at once.
    func apply(_ request: PairRequest, appState: AppState) async {
        checkTask?.cancel()
        server = request.url
        checkTask?.cancel()
        code = request.code
        cameraError = nil
        guard await check() != nil else {
            Haptics.shared.failed()
            return
        }
        if code.count == 6 { await pair(into: appState) }
    }

    /// Returns true when the payload is a Landline pairing link.
    func handleQR(_ payload: String, appState: AppState) -> Bool {
        guard let url = URL(string: payload.trimmingCharacters(in: .whitespacesAndNewlines)),
              case .pair(let server, let code)? = AppRouter.parse(url) else { return false }
        Task { await apply(PairRequest(url: server, code: code), appState: appState) }
        return true
    }
}
