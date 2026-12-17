import SwiftUI
import UIKit

/// The receipt transcript. It reads as text; a tap on a word makes it editable in place with that word selected,
/// so the first key replaces it. `UITextView` is used because the tap point must set `selectedRange`.
struct CorrectionTextView: UIViewRepresentable {
    let text: String
    /// Phrases that get the dotted green underline.
    var underlined: [String] = []
    @Binding var isEditing: Bool
    var isEditable = true
    var maxHeight: CGFloat? = nil
    /// Increase this value to start editing with the caret at the end (the `Edit` link).
    var editRequest = 0
    let onSave: (String) -> Void

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeUIView(context: Context) -> UITextView {
        let view = UITextView()
        view.backgroundColor = .clear
        view.textContainerInset = .zero
        view.textContainer.lineFragmentPadding = 0
        view.isScrollEnabled = false
        view.isEditable = false
        view.isSelectable = false
        view.autocorrectionType = .no
        view.spellCheckingType = .no
        view.autocapitalizationType = .sentences
        view.tintColor = LLUIColor.amber
        view.delegate = context.coordinator
        view.adjustsFontForContentSizeCategory = false
        view.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        view.setContentHuggingPriority(.required, for: .vertical)
        let tap = UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.tapped(_:)))
        tap.delegate = context.coordinator
        view.addGestureRecognizer(tap)
        view.inputAccessoryView = context.coordinator.makeAccessory()
        context.coordinator.textView = view
        context.coordinator.lastEditRequest = editRequest
        return view
    }

    func updateUIView(_ view: UITextView, context: Context) {
        let coordinator = context.coordinator
        coordinator.parent = self
        coordinator.dts = context.environment.dynamicTypeSize
        if !view.isFirstResponder {
            coordinator.render()
        }
        if coordinator.lastEditRequest != editRequest {
            coordinator.lastEditRequest = editRequest
            if isEditable {
                let end = (view.text as NSString).length
                DispatchQueue.main.async { coordinator.beginEditing(select: NSRange(location: end, length: 0)) }
            }
        }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: UITextView, context: Context) -> CGSize? {
        guard let width = proposal.width, width > 0, width.isFinite else { return nil }
        let fitting = uiView.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude))
        if let maxHeight, fitting.height > maxHeight {
            if !uiView.isScrollEnabled { uiView.isScrollEnabled = true }
            return CGSize(width: width, height: maxHeight)
        }
        if uiView.isScrollEnabled { uiView.isScrollEnabled = false }
        return CGSize(width: width, height: ceil(fitting.height))
    }

    final class Coordinator: NSObject, UITextViewDelegate, UIGestureRecognizerDelegate {
        var parent: CorrectionTextView
        weak var textView: UITextView?
        var dts: DynamicTypeSize = .large
        var lastEditRequest = 0
        private var renderedKey = ""
        private var finishing = false

        init(_ parent: CorrectionTextView) { self.parent = parent }

        // MARK: Text

        private var baseAttributes: [NSAttributedString.Key: Any] {
            let spec = LLFont.receipt
            let font = spec.uiFont(dts)
            let lineHeight = spec.scaled(spec.lineHeight ?? 27, dts)
            let paragraph = NSMutableParagraphStyle()
            paragraph.minimumLineHeight = lineHeight
            paragraph.maximumLineHeight = lineHeight
            return [
                .font: font,
                .foregroundColor: LLUIColor.ink,
                .kern: spec.tracking,
                .paragraphStyle: paragraph,
                .baselineOffset: (lineHeight - font.lineHeight) / 4,
            ]
        }

        func render() {
            guard let textView else { return }
            let key = parent.text + "|" + parent.underlined.joined(separator: "|") + "|\(dts)|\(textView.traitCollection.userInterfaceStyle.rawValue)"
            guard key != renderedKey else { return }
            renderedKey = key
            let attributed = NSMutableAttributedString(string: parent.text, attributes: baseAttributes)
            let whole = parent.text as NSString
            for phrase in Set(parent.underlined) where !phrase.isEmpty {
                var search = NSRange(location: 0, length: whole.length)
                while search.length > 0 {
                    let found = whole.range(of: phrase, options: [.caseInsensitive], range: search)
                    guard found.location != NSNotFound else { break }
                    attributed.addAttributes([
                        .underlineStyle: NSUnderlineStyle.single.rawValue | NSUnderlineStyle.patternDot.rawValue,
                        .underlineColor: LLUIColor.green,
                    ], range: found)
                    let next = found.location + found.length
                    search = NSRange(location: next, length: whole.length - next)
                }
            }
            textView.attributedText = attributed
            textView.typingAttributes = baseAttributes
            textView.invalidateIntrinsicContentSize()
        }

        // MARK: Editing

        @objc func tapped(_ recognizer: UITapGestureRecognizer) {
            guard let textView, parent.isEditable, !textView.isFirstResponder else { return }
            let point = recognizer.location(in: textView)
            var range = NSRange(location: (textView.text as NSString).length, length: 0)
            if let position = textView.closestPosition(to: point) {
                let word = textView.tokenizer.rangeEnclosingPosition(position, with: .word, inDirection: .storage(.forward))
                    ?? textView.tokenizer.rangeEnclosingPosition(position, with: .word, inDirection: .storage(.backward))
                if let word {
                    let start = textView.offset(from: textView.beginningOfDocument, to: word.start)
                    let length = textView.offset(from: word.start, to: word.end)
                    range = NSRange(location: start, length: length)
                } else {
                    range = NSRange(location: textView.offset(from: textView.beginningOfDocument, to: position), length: 0)
                }
            }
            beginEditing(select: range)
        }

        func beginEditing(select range: NSRange) {
            guard let textView, parent.isEditable, !textView.isFirstResponder else { return }
            finishing = false
            textView.isEditable = true
            textView.isSelectable = true
            textView.typingAttributes = baseAttributes
            textView.becomeFirstResponder()
            textView.selectedRange = range
            parent.isEditing = true
        }

        private func endEditing() {
            guard let textView else { return }
            finishing = true
            textView.resignFirstResponder()
            textView.isEditable = false
            textView.isSelectable = false
            parent.isEditing = false
        }

        @objc func saveTapped() {
            guard let textView else { return }
            let edited = textView.text.trimmingCharacters(in: .whitespacesAndNewlines)
            let changed = !edited.isEmpty && edited != parent.text
            endEditing()
            if changed {
                parent.onSave(edited)
            } else {
                renderedKey = ""
                render()
            }
        }

        @objc func cancelTapped() {
            endEditing()
            renderedKey = ""
            render()
        }

        func textViewDidChange(_ textView: UITextView) {
            textView.typingAttributes = baseAttributes
            textView.invalidateIntrinsicContentSize()
        }

        /// The keyboard went away without Save or Cancel. This is a cancel.
        func textViewDidEndEditing(_ textView: UITextView) {
            guard !finishing else { return }
            textView.isEditable = false
            textView.isSelectable = false
            renderedKey = ""
            render()
            DispatchQueue.main.async { self.parent.isEditing = false }
        }

        func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
            true
        }

        // MARK: Accessory bar

        /// `Cancel` and `Save` above the keyboard.
        func makeAccessory() -> UIView {
            let bar = UIView(frame: CGRect(x: 0, y: 0, width: 320, height: 48))
            bar.backgroundColor = LLUIColor.paper
            bar.autoresizingMask = [.flexibleWidth]

            let line = UIView()
            line.backgroundColor = LLUIColor.rule2
            line.translatesAutoresizingMaskIntoConstraints = false
            bar.addSubview(line)

            var cancelConfig = UIButton.Configuration.plain()
            cancelConfig.attributedTitle = AttributedString("Cancel", attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 17)]))
            cancelConfig.baseForegroundColor = LLUIColor.ink2
            cancelConfig.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: 16, bottom: 0, trailing: 16)
            let cancel = UIButton(configuration: cancelConfig)
            cancel.addTarget(self, action: #selector(cancelTapped), for: .touchUpInside)
            cancel.translatesAutoresizingMaskIntoConstraints = false
            bar.addSubview(cancel)

            var saveConfig = UIButton.Configuration.filled()
            saveConfig.attributedTitle = AttributedString("Save", attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 15, weight: .semibold)]))
            saveConfig.baseBackgroundColor = LLUIColor.ink
            saveConfig.baseForegroundColor = LLUIColor.paper
            saveConfig.cornerStyle = .capsule
            saveConfig.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: 18, bottom: 0, trailing: 18)
            let save = UIButton(configuration: saveConfig)
            save.addTarget(self, action: #selector(saveTapped), for: .touchUpInside)
            save.translatesAutoresizingMaskIntoConstraints = false
            bar.addSubview(save)

            NSLayoutConstraint.activate([
                line.topAnchor.constraint(equalTo: bar.topAnchor),
                line.leadingAnchor.constraint(equalTo: bar.leadingAnchor),
                line.trailingAnchor.constraint(equalTo: bar.trailingAnchor),
                line.heightAnchor.constraint(equalToConstant: 1),
                cancel.leadingAnchor.constraint(equalTo: bar.leadingAnchor),
                cancel.centerYAnchor.constraint(equalTo: bar.centerYAnchor),
                cancel.heightAnchor.constraint(equalToConstant: 44),
                save.trailingAnchor.constraint(equalTo: bar.trailingAnchor, constant: -8),
                save.centerYAnchor.constraint(equalTo: bar.centerYAnchor),
                save.heightAnchor.constraint(equalToConstant: 34),
            ])
            return bar
        }
    }
}
