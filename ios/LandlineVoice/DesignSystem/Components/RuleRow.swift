import SwiftUI

/// One correction rule: `heard → intended`, hit count, source badge.
struct RuleRow: View {
    let correction: Correction

    @Environment(\.dynamicTypeSize) private var dts

    var body: some View {
        HStack(spacing: 10) {
            rule
                .lineLimit(1)
                .truncationMode(.tail)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text("\(correction.hits ?? 0)×")
                .llFont(.meta)
                .monospacedDigit()
                .foregroundStyle(LLColor.dim)
            SourceBadge(VocabSource(correction.source))
        }
        .padding(.horizontal, 14)
        .frame(minHeight: 44)
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(correction.heard) becomes \(correction.intended), used \(correction.hits ?? 0) times, \(VocabSource(correction.source).label.lowercased())")
    }

    private var rule: Text {
        let heard = Text(correction.heard).font(LLFont.rule.font(dts)).foregroundStyle(LLColor.dim)
        let arrow = Text(" → ").font(LLFont.rule.font(dts)).foregroundStyle(LLColor.brass)
        let intended = Text(correction.intended).font(LLFont.ruleIntended.font(dts)).foregroundStyle(LLColor.ink)
        return Text("\(heard)\(arrow)\(intended)")
    }
}
