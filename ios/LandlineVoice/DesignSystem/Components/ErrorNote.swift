import SwiftUI

/// An error: the message, then one fix line.
struct ErrorNote: View {
    let error: LandlineError
    var actionTitle: String? = nil
    var action: (() -> Void)? = nil

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            Image(systemName: "exclamationmark.circle.fill")
                .font(.system(size: 14, weight: .semibold))
                .foregroundStyle(LLColor.red)
                .padding(.top, 2)
            VStack(alignment: .leading, spacing: 2) {
                Text(error.message)
                    .llFont(.pill)
                    .foregroundStyle(LLColor.ink)
                if !error.fix.isEmpty {
                    Text(error.fix)
                        .llFont(.chipMeta)
                        .foregroundStyle(LLColor.dim)
                }
                if let actionTitle, let action {
                    Button(actionTitle, action: action)
                        .llFont(.pill)
                        .foregroundStyle(LLColor.amberText)
                        .frame(minHeight: LLSpace.hitTarget)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .accessibilityElement(children: .combine)
    }
}
