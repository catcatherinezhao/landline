import SwiftUI
import AVFoundation

/// The scan tile. One button; the first tap asks for the camera, then the tile becomes the viewfinder
/// in the same frame with the same corner marks.
struct ScanTile: View {
    /// Receives each QR payload. Return true to stop scanning.
    let onCode: (String) -> Bool
    var onDenied: () -> Void = {}

    @Environment(\.llMetrics) private var metrics
    @Environment(\.colorScheme) private var scheme
    @State private var scanning = false

    private var shape: RoundedRectangle { RoundedRectangle(cornerRadius: 24, style: .continuous) }

    var body: some View {
        ZStack {
            if scanning {
                QRScannerView { payload in
                    if onCode(payload) { scanning = false }
                }
                .transition(.opacity)
                .accessibilityLabel("Camera viewfinder")
            } else {
                Button(action: start) {
                    VStack(spacing: 12) {
                        Image(systemName: "qrcode")
                            .font(.system(size: 40, weight: .regular))
                        Text("Scan QR code").llFont(.button)
                    }
                    .foregroundStyle(LLColor.ink)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .contentShape(Rectangle())
                }
                .buttonStyle(PressScaleStyle(scale: 0.98))
            }
            CornerMarks()
                .stroke(scanning ? Color.white : LLColor.ink, style: StrokeStyle(lineWidth: 2.5, lineCap: .round, lineJoin: .round))
                .padding(18)
                .allowsHitTesting(false)
                .accessibilityHidden(true)
        }
        .frame(maxWidth: .infinity)
        .frame(height: metrics.scanTileHeight)
        .background(scanning ? Color.black : LLColor.panel)
        .clipShape(shape)
        .overlay(shape.strokeBorder(LLColor.rule2, lineWidth: 1))
        .background(shape.llCardFill(LLColor.panel, scheme: scheme))
    }

    private func start() {
        guard AVCaptureDevice.default(for: .video) != nil else {
            onDenied()
            return
        }
        switch AVCaptureDevice.authorizationStatus(for: .video) {
        case .authorized:
            withAnimation(LLMotion.fade) { scanning = true }
        case .notDetermined:
            Task {
                let granted = await AVCaptureDevice.requestAccess(for: .video)
                await MainActor.run {
                    if granted {
                        withAnimation(LLMotion.fade) { scanning = true }
                    } else {
                        onDenied()
                    }
                }
            }
        default:
            onDenied()
        }
    }
}

/// Four corner marks, 26 pt long, with a 10 pt corner radius.
struct CornerMarks: Shape {
    func path(in rect: CGRect) -> Path {
        let length: CGFloat = 26
        let radius: CGFloat = 10
        var path = Path()
        // Top left
        path.move(to: CGPoint(x: rect.minX, y: rect.minY + length))
        path.addLine(to: CGPoint(x: rect.minX, y: rect.minY + radius))
        path.addQuadCurve(to: CGPoint(x: rect.minX + radius, y: rect.minY), control: CGPoint(x: rect.minX, y: rect.minY))
        path.addLine(to: CGPoint(x: rect.minX + length, y: rect.minY))
        // Top right
        path.move(to: CGPoint(x: rect.maxX - length, y: rect.minY))
        path.addLine(to: CGPoint(x: rect.maxX - radius, y: rect.minY))
        path.addQuadCurve(to: CGPoint(x: rect.maxX, y: rect.minY + radius), control: CGPoint(x: rect.maxX, y: rect.minY))
        path.addLine(to: CGPoint(x: rect.maxX, y: rect.minY + length))
        // Bottom right
        path.move(to: CGPoint(x: rect.maxX, y: rect.maxY - length))
        path.addLine(to: CGPoint(x: rect.maxX, y: rect.maxY - radius))
        path.addQuadCurve(to: CGPoint(x: rect.maxX - radius, y: rect.maxY), control: CGPoint(x: rect.maxX, y: rect.maxY))
        path.addLine(to: CGPoint(x: rect.maxX - length, y: rect.maxY))
        // Bottom left
        path.move(to: CGPoint(x: rect.minX + length, y: rect.maxY))
        path.addLine(to: CGPoint(x: rect.minX + radius, y: rect.maxY))
        path.addQuadCurve(to: CGPoint(x: rect.minX, y: rect.maxY - radius), control: CGPoint(x: rect.minX, y: rect.maxY))
        path.addLine(to: CGPoint(x: rect.minX, y: rect.maxY - length))
        return path
    }
}
