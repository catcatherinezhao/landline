import SwiftUI
import UIKit

/// The live transcript. Final words are ink, words that can still change are dim, and an amber caret follows the last word.
/// The type steps down as the prompt grows. Long prompts follow the last line under an 84 pt top mask.
struct TranscriptCanvas: View {
    private let finalText: String
    private let partial: String
    private let isLive: Bool

    init(final: String, partial: String, isLive: Bool) {
        self.finalText = final
        self.partial = partial
        self.isLive = isLive
    }

    @Environment(\.dynamicTypeSize) private var dts
    @Environment(\.llMetrics) private var metrics
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var following = true
    @State private var contentHeight: CGFloat = 0
    @State private var caretOn = true

    private static let endID = "transcript-end"
    private var count: Int { finalText.count + partial.count }
    private var spec: LLFont { LLFont.transcript(for: count, compact: metrics.compact) }
    private var isEmpty: Bool { finalText.isEmpty && partial.isEmpty }

    var body: some View {
        GeometryReader { geo in
            let overflow = contentHeight > geo.size.height + 1
            ScrollViewReader { proxy in
                ScrollView(.vertical, showsIndicators: false) {
                    VStack(spacing: 0) {
                        content
                            .frame(maxWidth: .infinity, alignment: .topLeading)
                            .padding(.top, 10)
                            .padding(.bottom, 6)
                        Color.clear.frame(height: 1).id(Self.endID)
                    }
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { contentHeight = $0 }
                }
                .scrollDisabled(!overflow)
                .scrollBounceBehavior(.basedOnSize)
                .simultaneousGesture(
                    DragGesture(minimumDistance: 12).onChanged { _ in
                        if isLive, overflow { following = false }
                    }
                )
                .onChange(of: count) { _, _ in
                    if following { scrollToEnd(proxy) }
                }
                .onChange(of: contentHeight) { _, _ in
                    if following { scrollToEnd(proxy) }
                }
                .onChange(of: isLive) { _, live in
                    if live { following = true }
                }
                .mask {
                    if overflow {
                        LinearGradient(
                            stops: [.init(color: .clear, location: 0), .init(color: .black, location: min(1, 84 / max(1, geo.size.height)))],
                            startPoint: .top, endPoint: .bottom)
                    } else {
                        Rectangle()
                    }
                }
                .overlay(alignment: .bottomTrailing) {
                    if !following, overflow {
                        Button {
                            following = true
                            scrollToEnd(proxy)
                        } label: {
                            Image(systemName: "arrow.down")
                                .font(.system(size: 15, weight: .semibold))
                                .foregroundStyle(LLColor.ink)
                                .frame(width: 36, height: 36)
                                .background(Circle().fill(LLColor.panel))
                                .overlay(Circle().strokeBorder(LLColor.rule2, lineWidth: 1))
                                .frame(width: LLSpace.hitTarget, height: LLSpace.hitTarget)
                        }
                        .accessibilityLabel("Go to the last line")
                        .transition(.opacity)
                    }
                }
            }
        }
        .dynamicTypeSize(...DynamicTypeSize.accessibility3)
        .task(id: isLive) {
            caretOn = true
            guard isLive, !reduceMotion else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .milliseconds(550))
                caretOn.toggle()
            }
        }
    }

    @ViewBuilder private var content: some View {
        if !isLive && isEmpty {
            Text("Tap or hold to talk")
                .llFont(metrics.compact ? .transcriptXLCompact : .transcriptXL)
                .foregroundStyle(LLColor.placeholder)
                .transition(.opacity)
        } else {
            transcript
                .font(spec.font(dts))
                .tracking(spec.tracking)
                .lineSpacing(spec.lineSpacing(dts))
                .animation(LLMotion.type, value: spec)
                .accessibilityLabel(isEmpty ? "Listening" : finalText + " " + partial)
        }
    }

    private var transcript: Text {
        var text = Text(finalText).foregroundStyle(LLColor.ink)
        if !partial.isEmpty {
            let spoken = Text((finalText.isEmpty ? "" : " ") + partial).foregroundStyle(LLColor.dim)
            text = Text("\(text)\(spoken)")
        }
        if isLive {
            let size = spec.scaled(spec.size, dts)
            let caret = Text(Image(uiImage: Self.caretImage(height: size * 1.05)).renderingMode(.template))
                .foregroundStyle(LLColor.amber.opacity(caretOn ? 1 : 0.15))
                .baselineOffset(-size * 0.18)
            text = Text("\(text)\(Text(isEmpty ? "" : "\u{2009}"))\(caret)")
        }
        return text
    }

    private func scrollToEnd(_ proxy: ScrollViewProxy) {
        if reduceMotion {
            proxy.scrollTo(Self.endID, anchor: .bottom)
        } else {
            withAnimation(LLMotion.fade) { proxy.scrollTo(Self.endID, anchor: .bottom) }
        }
    }

    private static var caretCache: [Int: UIImage] = [:]

    private static func caretImage(height: CGFloat) -> UIImage {
        let key = Int(height.rounded())
        if let cached = caretCache[key] { return cached }
        let size = CGSize(width: 2, height: CGFloat(max(8, key)))
        let image = UIGraphicsImageRenderer(size: size).image { _ in
            UIColor.black.setFill()
            UIBezierPath(roundedRect: CGRect(origin: .zero, size: size), cornerRadius: 1).fill()
        }.withRenderingMode(.alwaysTemplate)
        caretCache[key] = image
        return image
    }
}
