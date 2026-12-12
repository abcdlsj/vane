import SwiftUI

/// Smooth quadratic-bezier throughput sparkline matching Vane Desktop's PopoverView wave.
struct SparklineView: View {
    let points: [TrafficPoint]
    let active: Bool

    var body: some View {
        GeometryReader { geo in
            let w = geo.size.width
            let h = geo.size.height
            let coords = normalizedPoints(width: w, height: h)

            ZStack {
                if coords.count >= 2 {
                    areaPath(coords: coords, width: w, height: h)
                        .fill(
                            LinearGradient(
                                colors: [
                                    (active ? VanePalette.ok : VanePalette.fg3).opacity(active ? 0.16 : 0.08),
                                    Color.clear
                                ],
                                startPoint: .top,
                                endPoint: .bottom
                            )
                        )

                    linePath(coords: coords)
                        .stroke(
                            active ? VanePalette.ok : VanePalette.fg3.opacity(0.45),
                            style: StrokeStyle(lineWidth: 1.5, lineCap: .round, lineJoin: .round)
                        )
                } else {
                    Path { p in
                        p.move(to: CGPoint(x: 0, y: h - 2))
                        p.addLine(to: CGPoint(x: w, y: h - 2))
                    }
                    .stroke(VanePalette.line, lineWidth: 1)
                }
            }
        }
    }

    private func normalizedPoints(width: CGFloat, height: CGFloat) -> [CGPoint] {
        guard points.count >= 3, width > 0, height > 0 else { return [] }
        let smoothed: [Double] = points.indices.map { i in
            let a = points[max(0, i - 1)].downBps
            let b = points[i].downBps
            let c = points[min(points.count - 1, i + 1)].downBps
            return (a + b * 2 + c) / 4.0
        }
        let maxV = max(1_000_000.0, smoothed.max() ?? 1_000_000.0)
        return smoothed.enumerated().map { idx, v in
            let x = CGFloat(idx) / CGFloat(smoothed.count - 1) * width
            let ratio = active ? (v / maxV) : 0.06
            let y = height - CGFloat(ratio) * (height - 6) - 2
            return CGPoint(x: x, y: y)
        }
    }

    private func linePath(coords: [CGPoint]) -> Path {
        Path { p in
            guard let first = coords.first, let last = coords.last else { return }
            p.move(to: first)
            for i in 1..<(coords.count - 1) {
                let mid = CGPoint(
                    x: (coords[i].x + coords[i + 1].x) / 2,
                    y: (coords[i].y + coords[i + 1].y) / 2
                )
                p.addQuadCurve(to: mid, control: coords[i])
            }
            p.addLine(to: last)
        }
    }

    private func areaPath(coords: [CGPoint], width: CGFloat, height: CGFloat) -> Path {
        var p = linePath(coords: coords)
        p.addLine(to: CGPoint(x: width, y: height))
        p.addLine(to: CGPoint(x: 0, y: height))
        p.closeSubpath()
        return p
    }
}
