import SwiftUI
import WidgetKit

/// Lock Screen widget: one circular mic that opens `landline://listen`.
struct ListenAccessoryWidget: Widget {
    static let kind = "landline.listen.accessory"

    var body: some WidgetConfiguration {
        StaticConfiguration(kind: Self.kind, provider: ListenProvider()) { _ in
            ListenAccessoryView()
        }
        .configurationDisplayName("Listen")
        .description("Opens Landline with the microphone on.")
        .supportedFamilies([.accessoryCircular])
    }
}

struct ListenEntry: TimelineEntry {
    let date: Date
}

struct ListenProvider: TimelineProvider {
    func placeholder(in context: Context) -> ListenEntry { ListenEntry(date: Date()) }

    func getSnapshot(in context: Context, completion: @escaping (ListenEntry) -> Void) {
        completion(ListenEntry(date: Date()))
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<ListenEntry>) -> Void) {
        completion(Timeline(entries: [ListenEntry(date: Date())], policy: .never))
    }
}

struct ListenAccessoryView: View {
    var body: some View {
        ZStack {
            AccessoryWidgetBackground()
            Image(systemName: "mic.fill")
                .font(.system(size: 22, weight: .semibold))
                .widgetAccentable()
        }
        .widgetURL(URL(string: "landline://listen"))
        .containerBackground(for: .widget) { Color.clear }
        .accessibilityLabel("Listen")
    }
}
