import SwiftUI
import MapKit
import UIKit

// MARK: - Noir design language
//
// Black and white, like a festival print: paper, ink, hairlines, serif titles and
// monospaced captions. Colour is rare on purpose. It only shows up when the server
// recognises something unusual on a route, and each kind of discovery gets its own
// odd colour grade.

enum Noir {
    static let paper = Color(UIColor { $0.userInterfaceStyle == .dark
        ? UIColor(white: 0.035, alpha: 1)
        : UIColor(red: 0.953, green: 0.945, blue: 0.925, alpha: 1) })
    static let paperRaised = Color(UIColor { $0.userInterfaceStyle == .dark
        ? UIColor(white: 0.075, alpha: 1)
        : UIColor(red: 0.985, green: 0.980, blue: 0.965, alpha: 1) })
    static let ink = Color(UIColor { $0.userInterfaceStyle == .dark ? UIColor(white: 0.94, alpha: 1) : UIColor(white: 0.06, alpha: 1) })
    static let inkSoft = ink.opacity(0.55)
    static let inkFaint = ink.opacity(0.28)
    static let hairline = ink.opacity(0.16)

    static func title(_ style: Font.TextStyle = .title2) -> Font { .system(style, design: .serif).weight(.regular) }
    static func figure(_ style: Font.TextStyle = .title) -> Font { .system(style, design: .serif).weight(.light).monospacedDigit() }
    static let caption = Font.system(.caption2, design: .monospaced).weight(.medium)
    static let body = Font.system(.subheadline, design: .serif)
}

/// Uppercase, wide-tracked monospaced caption: the credits font.
struct Slate: View {
    let text: String
    var color: Color = Noir.inkSoft
    init(_ text: String, color: Color = Noir.inkSoft) { self.text = text; self.color = color }
    var body: some View {
        Text(text.uppercased()).font(Noir.caption).tracking(1.6).foregroundStyle(color)
            .lineLimit(2).fixedSize(horizontal: false, vertical: true)
    }
}

struct Hairline: View {
    var body: some View { Rectangle().fill(Noir.hairline).frame(height: 0.5).accessibilityHidden(true) }
}

/// Section header: small slate over a serif title and a rule.
struct NoirHeader: View {
    let kicker: String
    let title: String
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Slate(kicker)
            Text(title).font(Noir.title(.title2)).foregroundStyle(Noir.ink)
                .accessibilityAddTraits(.isHeader)
            Hairline().padding(.top, 2)
        }
    }
}

// MARK: - Anomalies: the only colour in the app

/// A colour grade for a discovery that is genuinely unusual. Facts that almost every
/// ride produces (longest segment, stop summary, crossings, lights) stay monochrome.
struct Anomaly: Equatable {
    let name: String
    let colors: [Color]

    var gradient: LinearGradient { LinearGradient(colors: colors, startPoint: .leading, endPoint: .trailing) }
    var diagonal: LinearGradient { LinearGradient(colors: colors, startPoint: .topLeading, endPoint: .bottomTrailing) }

    static func of(_ fact: MobileFact) -> Anomaly? {
        let id = fact.id
        if id == "coffee_stop" {
            return Anomaly(name: "Tobacco", colors: [rgb(0xF2B33D), rgb(0xB8322A), rgb(0x3A0D2E)])
        }
        if id == "route_highlights" {
            return Anomaly(name: "Lagoon", colors: [rgb(0x7CF5E0), rgb(0x3E7BFA), rgb(0x8B2CF5)])
        }
        if id == "heart_rate_change" {
            return Anomaly(name: "Pulse", colors: [rgb(0xFF2E63), rgb(0xFF7AC6), rgb(0x6A00F4)])
        }
        if id.hasPrefix("acceleration_") {
            return Anomaly(name: "Velocity", colors: [rgb(0xD7FF3A), rgb(0x2EF2B0), rgb(0x00A3FF)])
        }
        if id.hasPrefix("deceleration_") {
            return Anomaly(name: "Brake", colors: [rgb(0x5B2BFF), rgb(0xFF4F7B), rgb(0xFFB36B)])
        }
        return nil
    }

    private static func rgb(_ hex: UInt32) -> Color {
        Color(red: Double((hex >> 16) & 0xFF) / 255, green: Double((hex >> 8) & 0xFF) / 255, blue: Double(hex & 0xFF) / 255)
    }
}

extension MobileActivity {
    /// The first unusual discovery on this activity, if any.
    var anomaly: (fact: MobileFact, grade: Anomaly)? {
        for fact in facts ?? [] { if let grade = Anomaly.of(fact) { return (fact, grade) } }
        return nil
    }
    var symbolName: String { type.lowercased().contains("ride") ? "bicycle" : "figure.run" }
}

// MARK: - Route still: a black and white map frame

/// Fits a route into a frame using Web Mercator, so a drawn route lines up exactly
/// with an `MKMapSnapshotter` image rendered for the same `mapRect`.
struct RouteFrame {
    let mapRect: MKMapRect
    let size: CGSize

    init?(coordinates: [CLLocationCoordinate2D], size: CGSize, padding: Double = 0.18) {
        guard coordinates.count > 1, size.width > 1, size.height > 1 else { return nil }
        let points = coordinates.map(MKMapPoint.init)
        var minX = Double.infinity, minY = Double.infinity, maxX = -Double.infinity, maxY = -Double.infinity
        for p in points { minX = min(minX, p.x); minY = min(minY, p.y); maxX = max(maxX, p.x); maxY = max(maxY, p.y) }
        var width = max(maxX - minX, 400), height = max(maxY - minY, 400)
        width *= 1 + padding * 2; height *= 1 + padding * 2
        let aspect = size.width / size.height
        if width / height > aspect { height = width / aspect } else { width = height * aspect }
        let center = MKMapPoint(x: (minX + maxX) / 2, y: (minY + maxY) / 2)
        mapRect = MKMapRect(x: center.x - width / 2, y: center.y - height / 2, width: width, height: height)
        self.size = size
    }

    func point(_ coordinate: CLLocationCoordinate2D) -> CGPoint {
        let p = MKMapPoint(coordinate)
        return CGPoint(x: (p.x - mapRect.minX) / mapRect.width * size.width, y: (p.y - mapRect.minY) / mapRect.height * size.height)
    }

    func path(_ coordinates: [CLLocationCoordinate2D]) -> Path {
        var path = Path()
        for (index, coordinate) in coordinates.enumerated() {
            index == 0 ? path.move(to: point(coordinate)) : path.addLine(to: point(coordinate))
        }
        return path
    }
}

@MainActor
final class MapStillCache {
    static let shared = MapStillCache()
    private let cache = NSCache<NSString, UIImage>()
    private var inFlight: [String: Task<UIImage?, Never>] = [:]

    func image(for frame: RouteFrame, dark: Bool, scale: CGFloat) async -> UIImage? {
        let r = frame.mapRect
        let key = String(format: "%.0f:%.0f:%.0f:%.0f:%.0fx%.0f:%d", r.minX, r.minY, r.width, r.height, frame.size.width, frame.size.height, dark ? 1 : 0)
        if let hit = cache.object(forKey: key as NSString) { return hit }
        if let running = inFlight[key] { return await running.value }
        let task = Task<UIImage?, Never> {
            let options = MKMapSnapshotter.Options()
            options.mapRect = r
            options.size = frame.size
            options.mapType = .mutedStandard
            options.pointOfInterestFilter = .excludingAll
            options.showsBuildings = false
            options.traitCollection = UITraitCollection(traitsFrom: [
                UITraitCollection(userInterfaceStyle: dark ? .dark : .light),
                UITraitCollection(displayScale: scale),
            ])
            return try? await MKMapSnapshotter(options: options).start().image
        }
        inFlight[key] = task
        let image = await task.value
        inFlight[key] = nil
        if let image { cache.setObject(image, forKey: key as NSString) }
        return image
    }
}

/// The card's map: a desaturated, high-contrast snapshot with the route drawn in ink.
/// If the activity holds an anomaly, its segment or locations are drawn in its grade.
struct RouteStill: View {
    let coordinates: [CLLocationCoordinate2D]
    let anomaly: (fact: MobileFact, grade: Anomaly)?
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.displayScale) private var displayScale
    @State private var snapshot: UIImage?

    var body: some View {
        GeometryReader { geometry in
            let frame = RouteFrame(coordinates: coordinates, size: geometry.size)
            ZStack {
                Noir.paperRaised
                if let snapshot {
                    Image(uiImage: snapshot).resizable()
                        .grayscale(1).contrast(colorScheme == .dark ? 1.5 : 1.25)
                        .opacity(colorScheme == .dark ? 0.55 : 0.5)
                        .transition(.opacity)
                }
                if let frame { routeLayer(frame) }
                Grain().opacity(colorScheme == .dark ? 0.09 : 0.06).blendMode(.overlay)
            }
            .task(id: "\(geometry.size.width)x\(geometry.size.height)-\(colorScheme == .dark)") {
                guard let frame else { return }
                let image = await MapStillCache.shared.image(for: frame, dark: colorScheme == .dark, scale: displayScale)
                withAnimation(.easeOut(duration: 0.6)) { snapshot = image }
            }
        }
    }

    @ViewBuilder
    private func routeLayer(_ frame: RouteFrame) -> some View {
        let route = frame.path(coordinates)
        Canvas { context, _ in
            context.stroke(route, with: .color(Noir.paper.opacity(0.9)), style: StrokeStyle(lineWidth: 5, lineCap: .round, lineJoin: .round))
            context.stroke(route, with: .color(Noir.ink), style: StrokeStyle(lineWidth: 1.8, lineCap: .round, lineJoin: .round))
            if let first = coordinates.first {
                let p = frame.point(first)
                context.fill(Path(ellipseIn: CGRect(x: p.x - 3.5, y: p.y - 3.5, width: 7, height: 7)), with: .color(Noir.ink))
            }
            if let last = coordinates.last {
                let p = frame.point(last)
                context.stroke(Path(CGRect(x: p.x - 3.5, y: p.y - 3.5, width: 7, height: 7)), with: .color(Noir.ink), lineWidth: 1.4)
            }
        }
        if let anomaly { AnomalyMark(fact: anomaly.fact, grade: anomaly.grade) { frame.point($0) } }
    }
}

/// Draws an anomaly's segment and points in its colour grade, with a soft bloom.
/// `project` maps coordinates into the local view space.
struct AnomalyMark: View {
    let fact: MobileFact
    let grade: Anomaly
    let project: (CLLocationCoordinate2D) -> CGPoint?

    var body: some View {
        let path = (fact.path ?? []).filter(\.isValid).map { CLLocationCoordinate2D(latitude: $0.lat, longitude: $0.lon) }
        let points = (fact.points ?? []).map { CLLocationCoordinate2D(latitude: $0.lat, longitude: $0.lon) }
            .filter { RoutePoint(lat: $0.latitude, lon: $0.longitude).isValid }
        let segment: Path = {
            var p = Path()
            var started = false
            for c in path { guard let pt = project(c) else { continue }; started ? p.addLine(to: pt) : p.move(to: pt); started = true }
            return p
        }()
        let dots = points.compactMap(project)
        ZStack {
            Group {
                segment.stroke(grade.diagonal, style: StrokeStyle(lineWidth: 9, lineCap: .round, lineJoin: .round)).blur(radius: 7).opacity(0.75)
                segment.stroke(grade.diagonal, style: StrokeStyle(lineWidth: 3.2, lineCap: .round, lineJoin: .round))
            }.opacity(path.count > 1 ? 1 : 0)
            ForEach(Array(dots.enumerated()), id: \.offset) { _, p in
                Circle().fill(grade.diagonal).frame(width: 26, height: 26).blur(radius: 9).opacity(0.8).position(p)
                Circle().fill(grade.diagonal).frame(width: 8, height: 8).overlay(Circle().stroke(Noir.paper, lineWidth: 1.2)).position(p)
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

/// Static film grain. Seeded so cells don't flicker as they re-render.
struct Grain: View {
    var body: some View {
        Canvas { context, size in
            var seed: UInt64 = 0x9E3779B97F4A7C15
            func next() -> Double { seed = seed &* 6364136223846793005 &+ 1442695040888963407; return Double(seed >> 33) / Double(1 << 31) }
            let count = Int(size.width * size.height / 90)
            for _ in 0..<count {
                let rect = CGRect(x: next() * size.width, y: next() * size.height, width: 1, height: 1)
                context.fill(Path(rect), with: .color(next() > 0.5 ? .white : .black))
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

/// A small label for an anomaly: gradient diamond and the fact title in monospaced caps.
struct AnomalyTag: View {
    let title: String
    let grade: Anomaly
    var body: some View {
        HStack(spacing: 8) {
            Rectangle().fill(grade.diagonal).frame(width: 7, height: 7).rotationEffect(.degrees(45))
            Text(title.uppercased()).font(Noir.caption).tracking(1.6)
                .foregroundStyle(grade.gradient)
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Unusual: \(title)")
    }
}

extension View {
    /// Paper background for scrolling screens, lists included.
    func noirScreen() -> some View {
        scrollContentBackground(.hidden).background(Noir.paper.ignoresSafeArea())
    }
}
