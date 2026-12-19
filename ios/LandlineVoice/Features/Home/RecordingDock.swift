import SwiftUI

/// The dock. Idle shows the mic plus a quiet Type button. Recording shows the level meter,
/// an inline text input (typing immediately stops and discards voice), and Cancel/Route.
/// Typing mode keeps the same composer focused with Cancel and Send.
struct RecordingDock: View {
    @Bindable var model: HomeModel
    let namespace: Namespace.ID
    var composerFocused: FocusState<Bool>.Binding

    @Environment(\.llMetrics) private var metrics

    var body: some View {
        VStack(spacing: 0) {
            if model.isRecording {
                MeterRow(model: model)
                    .transition(.opacity)
            }
            if model.phase == .latched || model.phase == .typing {
                composerField
                    .padding(.horizontal, metrics.screenMargin)
                    .padding(.top, model.phase == .typing ? 12 : 6)

                HStack(spacing: 12) {
                    ActionCapsule("Cancel", style: .outline, height: metrics.actionHeight) {
                        composerFocused.wrappedValue = false
                        model.cancel()
                    }
                    .frame(width: metrics.cancelWidth)
                    .disabled(model.isSendingTyped)
                    .transition(.opacity.combined(with: .scale(scale: 0.9)))

                    if model.phase == .typing {
                        ActionCapsule(
                            "Send",
                            systemImage: "arrow.up",
                            style: .amber,
                            height: metrics.actionHeight,
                            isLoading: model.isSendingTyped,
                            namespace: namespace
                        ) {
                            composerFocused.wrappedValue = false
                            model.sendTyped()
                        }
                        .disabled(!model.canSendTyped)
                    } else {
                        ActionCapsule("Route", systemImage: "arrow.up", style: .amber, height: metrics.actionHeight, namespace: namespace) {
                            composerFocused.wrappedValue = false
                            model.route()
                        }
                    }
                }
                .padding(.horizontal, metrics.screenMargin)
                .padding(.top, 10)
                .padding(.bottom, 18)
            } else {
                ZStack {
                    if model.phase == .holding {
                        CancelZone(active: model.inCancelZone)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(.leading, metrics.screenMargin + 4)
                            .transition(.opacity)
                    }
                    MicButton(
                        phase: micPhase,
                        namespace: namespace,
                        onDown: { model.micDown() },
                        onUp: { model.micUp($0) },
                        onDrag: { model.micDrag($0) }
                    )
                    if model.phase == .idle {
                        typeButton
                            .frame(maxWidth: .infinity, alignment: .trailing)
                            .padding(.trailing, metrics.screenMargin + 4)
                            .transition(.opacity)
                    }
                }
                .frame(maxWidth: .infinity)
                .frame(height: metrics.dockHeight)
            }
        }
    }

    private var composerField: some View {
        TextField(
            model.phase == .latched ? "Type instead..." : "Type a prompt...",
            text: $model.typedText,
            axis: .vertical
        )
        .llFont(.row)
        .foregroundStyle(LLColor.ink)
        .tint(LLColor.amber)
        .lineLimit(1...6)
        .focused(composerFocused)
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .background(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .fill(LLColor.panel)
                .overlay(
                    RoundedRectangle(cornerRadius: 16, style: .continuous)
                        .strokeBorder(composerFocused.wrappedValue ? LLColor.amber : LLColor.rule2, lineWidth: 1)
                )
        )
        .onChange(of: model.typedText) { _, _ in
            model.handleTypedTextChanged()
        }
    }

    private var typeButton: some View {
        Button {
            model.startTyping()
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(60))
                composerFocused.wrappedValue = true
            }
        } label: {
            Image(systemName: "keyboard")
                .font(.system(size: 18, weight: .medium))
                .foregroundStyle(LLColor.ink2)
                .frame(width: 52, height: 52)
                .background(Circle().fill(LLColor.panel))
                .overlay(Circle().strokeBorder(LLColor.rule2, lineWidth: 1))
        }
        .buttonStyle(PressScaleStyle())
        .accessibilityLabel("Type prompt")
    }

    private var micPhase: MicButton.Phase {
        switch model.phase {
        case .idle, .latched, .typing: return .idle
        case .arming: return .pressed
        case .holding: return .holding
        case .committing: return .busy
        }
    }
}

/// Red dot, timer `m:ss` and level bars. Above xxLarge type the timer stacks above the bars.
private struct MeterRow: View {
    let model: HomeModel

    @Environment(\.dynamicTypeSize) private var dts
    @Environment(\.llMetrics) private var metrics

    var body: some View {
        Group {
            if dts > .xxLarge {
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 10) { dot; timer }
                    LevelMeter(levels: model.levels)
                }
            } else {
                HStack(spacing: 10) {
                    dot
                    timer
                    LevelMeter(levels: model.levels)
                }
                .frame(height: metrics.meterRowHeight)
            }
        }
        .padding(.horizontal, metrics.canvasMargin)
    }

    private var dot: some View {
        Circle()
            .fill(LLColor.red)
            .frame(width: 9, height: 9)
            .llPulse(low: 0.35, period: 1.6)
            .accessibilityHidden(true)
    }

    private var timer: some View {
        Text(LLDate.clock(TimeInterval(model.elapsedSeconds)))
            .llFont(.timer)
            .foregroundStyle(model.timerIsRed ? LLColor.red : LLColor.ink)
            .frame(minWidth: 40, alignment: .leading)
            .accessibilityLabel("Recording time")
            .accessibilityValue("\(model.elapsedSeconds / 60) minutes \(model.elapsedSeconds % 60) seconds")
    }
}

/// Shown at the leading edge of the dock during a hold. Release here to discard.
private struct CancelZone: View {
    let active: Bool

    var body: some View {
        VStack(spacing: 6) {
            Image(systemName: "xmark")
                .font(.system(size: 17, weight: .semibold))
                .foregroundStyle(active ? Color.white : LLColor.ink2)
                .frame(width: 52, height: 52)
                .background(Circle().fill(active ? LLColor.red : LLColor.panel))
                .overlay(Circle().strokeBorder(active ? Color.clear : LLColor.rule2, lineWidth: 1))
                .scaleEffect(active ? 1.08 : 1)
            Text("Cancel")
                .llFont(.chipMeta)
                .foregroundStyle(active ? LLColor.red : LLColor.dim)
        }
        .animation(LLMotion.press, value: active)
        .accessibilityHidden(true)
    }
}
