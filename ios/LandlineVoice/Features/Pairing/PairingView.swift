import SwiftUI

/// Pairing: wordmark, title, scan tile, `or`, Server, Code, Pair.
struct PairingView: View {
    @Environment(AppState.self) private var appState
    @Environment(\.llMetrics) private var metrics
    @Environment(\.dynamicTypeSize) private var dts
    @State private var model = PairingModel()
    @FocusState private var serverFocused: Bool

    var body: some View {
        @Bindable var model = model
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                wordmark
                    .padding(.top, 14)
                Text("Pair with your Mac")
                    .llFont(.screenTitle)
                    .foregroundStyle(LLColor.ink)
                    .padding(.top, 26)
                    .padding(.bottom, 22)
                    .accessibilityAddTraits(.isHeader)

                if let notice = appState.pairingNotice {
                    ErrorNote(error: notice).padding(.bottom, 16)
                }

                ScanTile(onCode: { payload in
                    model.handleQR(payload, appState: appState)
                }, onDenied: {
                    model.cameraError = .cameraDenied
                    Haptics.shared.failed()
                })
                if let error = model.cameraError {
                    ErrorNote(error: error).padding(.top, 12)
                }

                orDivider
                    .padding(.top, 22)
                    .padding(.bottom, 18)

                SectionLabel("Server").padding(.leading, 2).padding(.bottom, 8)
                serverField
                if let error = model.reachError {
                    ErrorNote(error: error).padding(.top, 10)
                }

                SectionLabel("Code").padding(.leading, 2).padding(.top, 18).padding(.bottom, 8)
                CodeField(code: $model.code)
                if let error = model.pairError {
                    ErrorNote(error: error).padding(.top, 10)
                }
            }
            .padding(.horizontal, metrics.pairingMargin)
            .padding(.bottom, 24)
        }
        .scrollDismissesKeyboard(.interactively)
        .scrollBounceBehavior(.basedOnSize)
        .safeAreaInset(edge: .bottom, spacing: 0) {
            ActionCapsule("Pair", style: .ink, isLoading: model.isPairing) {
                Task { await model.pair(into: appState) }
            }
            .disabled(!model.canPair)
            .padding(.horizontal, metrics.pairingMargin)
            .padding(.top, 8)
            .padding(.bottom, 14)
            .background(LLColor.paper)
        }
        .background(LLColor.paper.ignoresSafeArea())
        .onAppear { consumeRequest() }
        .onChange(of: appState.pendingPair) { _, _ in consumeRequest() }
    }

    private var wordmark: some View {
        let land = Text("Land").font(LLFont.wordmark.font(dts)).foregroundStyle(LLColor.ink)
        var upright = LLFont.wordmark
        upright.italic = false
        let line = Text("line.").font(upright.font(dts)).foregroundStyle(LLColor.amber)
        return Text("\(land)\(line)")
            .tracking(LLFont.wordmark.tracking)
            .accessibilityLabel("Landline")
    }

    private var orDivider: some View {
        HStack(spacing: 12) {
            DashedDivider(color: LLColor.rule2)
            Text("or")
                .llFont(.sectionLabel)
                .foregroundStyle(LLColor.dim)
            DashedDivider(color: LLColor.rule2)
        }
    }

    private var serverField: some View {
        @Bindable var model = model
        return HStack(spacing: 10) {
            Image(systemName: "lock")
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(LLColor.dim)
                .accessibilityHidden(true)
            TextField("", text: $model.server, prompt: Text("https://").foregroundStyle(LLColor.placeholder))
                .llFont(.fieldMono)
                .foregroundStyle(LLColor.ink)
                .keyboardType(.URL)
                .textContentType(.URL)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.done)
                .focused($serverFocused)
                .accessibilityLabel("Server")
            reachMark
        }
        .llField(focused: serverFocused)
    }

    @ViewBuilder private var reachMark: some View {
        switch model.reach {
        case .empty:
            EmptyView()
        case .checking:
            ProgressView().controlSize(.small).accessibilityLabel("Checking")
        case .reachable:
            Image(systemName: "checkmark")
                .font(.system(size: 11, weight: .heavy))
                .foregroundStyle(LLColor.panel)
                .frame(width: 22, height: 22)
                .background(Circle().fill(LLColor.green))
                .accessibilityLabel("Reachable")
        case .failed:
            Image(systemName: "xmark")
                .font(.system(size: 11, weight: .heavy))
                .foregroundStyle(LLColor.panel)
                .frame(width: 22, height: 22)
                .background(Circle().fill(LLColor.red))
                .accessibilityLabel("Not reachable")
        }
    }

    private func consumeRequest() {
        guard let request = appState.pendingPair else { return }
        appState.pendingPair = nil
        serverFocused = false
        Task { await model.apply(request, appState: appState) }
    }
}
