import SwiftUI
import UIKit

/// The receipt: status, target, time, the transcript and the Learned chips.
/// Correction is editing: tap a word, type, Save.
struct ReceiptCard: View {
    let dispatch: Dispatch
    var learned: [Correction] = []
    var maxTextHeight: CGFloat? = nil
    /// Saves the edited transcript. Returns false when the save failed.
    let onCorrect: (String) async -> Bool
    let onRetry: () -> Void
    var onResend: (() -> Void)? = nil
    var onDismiss: (() -> Void)? = nil

    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var isEditing = false
    @State private var editRequest = 0
    @State private var isSaving = false
    @State private var saveFailed = false
    @State private var dragY: CGFloat = 0

    private var shape: RoundedRectangle { RoundedRectangle(cornerRadius: 18, style: .continuous) }
    /// A recording that is still on this device has no transcript on the server to correct.
    private var canEdit: Bool { !dispatch.isLocal && !dispatch.transcript.isEmpty && !isSaving }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            transcript
                .padding(.top, 12)
                .padding(.bottom, 4)
            if saveFailed {
                ErrorNote(error: .server(message: "The correction was not saved.", fix: "Check the connection, then tap Edit and Save again."))
                    .padding(.vertical, 6)
            }
            if !isEditing { footer }
        }
        .padding(.horizontal, 16)
        .padding(.top, 14)
        .padding(.bottom, isEditing ? 14 : 6)
        .background(shape.llCardFill(LLColor.panel, scheme: scheme))
        .overlay(shape.strokeBorder(isEditing ? LLColor.ink : LLColor.rule2, lineWidth: isEditing ? 2 : 1))
        .contentShape(shape)
        .contextMenu {
            if !isEditing {
                Button {
                    UIPasteboard.general.string = dispatch.transcript
                } label: {
                    Label("Copy", systemImage: "doc.on.doc")
                }
                .disabled(dispatch.transcript.isEmpty)
                if let onResend, !dispatch.isLocal {
                    Button(action: onResend) { Label("Resend", systemImage: "arrow.up") }
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 10)
        .offset(y: dragY)
        .opacity(dragY < 0 ? Double(max(0.3, 1 + dragY / 160)) : 1)
        .simultaneousGesture(dismissGesture)
        .animation(LLMotion.fade, value: isEditing)
        .accessibilityAction(named: "Dismiss") { onDismiss?() }
    }

    private var header: some View {
        HStack(spacing: 8) {
            StatusDisc(status: dispatch.status)
            Text(dispatch.status.word)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(dispatch.status.wordColor)
                .fixedSize()
            ThreadPill(title: dispatch.target.displayTitle)
            Spacer(minLength: 4)
            TimelineView(.periodic(from: .now, by: 30)) { timeline in
                Text(LLDate.relative(dispatch.date, now: timeline.date))
                    .llFont(.meta)
                    .foregroundStyle(LLColor.dim)
                    .fixedSize()
            }
        }
    }

    @ViewBuilder private var transcript: some View {
        if dispatch.transcript.isEmpty {
            Text(dispatch.displayText)
                .llFont(.receipt)
                .foregroundStyle(LLColor.dim)
                .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            CorrectionTextView(
                text: dispatch.transcript,
                underlined: underlined,
                isEditing: $isEditing,
                isEditable: canEdit,
                maxHeight: maxTextHeight,
                editRequest: editRequest,
                onSave: save
            )
        }
    }

    private var footer: some View {
        HStack(alignment: .center, spacing: 8) {
            if dispatch.status == .failed {
                Text(dispatch.isLocal ? LandlineError.dispatchFailed.fix : "Tap Retry to send it again.")
                    .llFont(.chipMeta)
                    .foregroundStyle(LLColor.dim)
                    .frame(maxWidth: .infinity, alignment: .leading)
                link("Retry", action: onRetry)
            } else {
                chips
                Spacer(minLength: 4)
                if isSaving {
                    ProgressView().controlSize(.small)
                } else if canEdit {
                    link("Edit") { editRequest += 1 }
                }
            }
        }
        .frame(minHeight: LLSpace.hitTarget)
    }

    /// At most 2 chips, then `+N`. No learned items means no chip.
    @ViewBuilder private var chips: some View {
        if !learned.isEmpty {
            ViewThatFits(in: .horizontal) {
                chipRow(count: 2)
                chipRow(count: 1)
            }
            .transition(.scale(scale: 0.94).combined(with: .opacity))
        }
    }

    private func chipRow(count: Int) -> some View {
        HStack(spacing: 6) {
            ForEach(learned.prefix(count)) { item in
                LearnedChip(heard: item.heard, intended: item.intended)
            }
            if learned.count > count { MoreChip(count: learned.count - count) }
        }
    }

    private func link(_ title: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .llFont(.pill)
                .foregroundStyle(LLColor.amberText)
                .frame(minWidth: LLSpace.hitTarget, minHeight: LLSpace.hitTarget, alignment: .trailing)
                .contentShape(Rectangle())
        }
        .buttonStyle(PressScaleStyle())
    }

    /// Words changed by the server and by the user have a dotted green underline.
    private var underlined: [String] {
        (dispatch.appliedCorrections ?? []).map(\.intended) + learned.map(\.intended)
    }

    private var dismissGesture: some Gesture {
        DragGesture(minimumDistance: 16)
            .onChanged { value in
                guard !isEditing, onDismiss != nil, value.translation.height < 0,
                      abs(value.translation.height) > abs(value.translation.width) else { return }
                dragY = value.translation.height
            }
            .onEnded { value in
                guard dragY < 0 else { return }
                if value.translation.height < -44 {
                    onDismiss?()
                }
                withAnimation(LLMotion.fade) { dragY = 0 }
            }
    }

    private func save(_ text: String) {
        isSaving = true
        saveFailed = false
        Task {
            let ok = await onCorrect(text)
            withAnimation(LLMotion.resolve(LLMotion.chip, reduceMotion: reduceMotion)) {
                isSaving = false
                saveFailed = !ok
            }
        }
    }
}
