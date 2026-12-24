import SwiftUI
import MapKit

extension MobileActivity {
    var coordinates: [CLLocationCoordinate2D] {
        (route ?? []).filter(\.isValid).map { CLLocationCoordinate2D(latitude: $0.lat, longitude: $0.lon) }
    }

    var routeMessage: String {
        if routeStatus == "error" { return "Route could not be loaded. Pull to refresh." }
        if type.lowercased().contains("virtual") { return "Virtual activity without GPS" }
        if routeStatus == nil { return "Route preview unavailable on this server." }
        return "No GPS route recorded"
    }

    var dateLabel: String {
        guard let date = try? Date(startTime, strategy: .iso8601) else { return startTime }
        return date.formatted(date: .abbreviated, time: .shortened)
    }
}

extension Color {
    /// Supporting text. The system secondary colour is only about 3.4:1 on white.
    static let quiet = Color.primary.opacity(0.66)

    init?(hex: String?) {
        guard let hex, hex.hasPrefix("#"), hex.count == 7, let value = UInt32(hex.dropFirst(), radix: 16) else { return nil }
        self.init(red: Double(value >> 16 & 0xFF) / 255, green: Double(value >> 8 & 0xFF) / 255, blue: Double(value & 0xFF) / 255)
    }
}

extension MobileFact {
    static let stopSummaryID = "stop_summary"

    /// Colour is reserved for facts; the server assigns one per fact type.
    var tint: Color { Color(hex: color) ?? .primary }

    var symbol: String {
        switch id {
        case "coffee_stop": return "cup.and.saucer.fill"
        case "route_highlights": return "building.columns.fill"
        case "longest_segment": return "road.lanes"
        case "heart_rate_change": return "heart.fill"
        case "road_crossings": return "arrow.triangle.branch"
        case MobileFact.stopSummaryID: return "pause.fill"
        default: return title.contains("km/h") ? "speedometer" : "sparkles"
        }
    }

    /// Lower is more interesting. Records come first, then what is unique to a ride.
    fileprivate var rank: Int {
        if let badgeLabel, !badgeLabel.isEmpty { return 0 }
        switch id {
        case "coffee_stop": return 1
        case "route_highlights": return 2
        case "longest_segment": return 4
        case "road_crossings": return 5
        default: return 3
        }
    }
}

extension MobileActivity {
    /// The one fact worth showing in the feed. Stop totals already have their own line.
    var highlight: MobileFact? {
        (facts ?? []).filter { $0.id != MobileFact.stopSummaryID }.enumerated()
            .min { ($0.element.rank, $0.offset) < ($1.element.rank, $1.offset) }?.element
    }

    /// Older servers ignore the day filter and return the latest activities, so check
    /// the date too. The margin covers any difference between UTC and local days.
    func isNear(day: String) -> Bool {
        guard let start = try? Date(startTime, strategy: .iso8601),
              let midnight = try? Date("\(day)T00:00:00Z", strategy: .iso8601) else { return false }
        return (-14 * 3600 ..< 38 * 3600).contains(start.timeIntervalSince(midnight))
    }

    /// Optional map lookups get a small icon instead of a line of text.
    var mapStatusSymbol: String? {
        switch processingStatus {
        case "maps_error": return "mappin.slash"
        case "maps_pending": return "clock"
        default: return nil
        }
    }
}

struct FactIcon: View {
    let fact: MobileFact
    @ScaledMetric(relativeTo: .headline) private var size = 32

    var body: some View {
        Image(systemName: fact.symbol)
            .font(.system(size: size * 0.45, weight: .semibold))
            .foregroundStyle(fact.tint)
            .frame(width: size, height: size)
            .background(fact.tint.opacity(0.14), in: RoundedRectangle(cornerRadius: size * 0.25))
            .accessibilityHidden(true)
    }
}

struct SectionHeading: View {
    let title: String

    var body: some View {
        Text(title)
            .font(.title3.weight(.semibold))
            .foregroundStyle(Color.primary)
            .textCase(nil)
            .accessibilityAddTraits(.isHeader)
    }
}

struct ActivityHeading: View {
    let activity: MobileActivity

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            SectionHeading(title: activity.name)
            Text("\(activity.typeLabel) · \(activity.dateLabel)")
                .font(.subheadline)
                .foregroundStyle(Color.quiet)
        }
        .fixedSize(horizontal: false, vertical: true)
    }
}

struct ActivityMetrics: View {
    let activity: MobileActivity

    var body: some View {
        Text("\(activity.distance)  ·  \(activity.duration)")
            .font(.headline.monospacedDigit())
            .fixedSize(horizontal: false, vertical: true)
    }
}

struct FactRow: View {
    let fact: MobileFact

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            FactIcon(fact: fact)
            VStack(alignment: .leading, spacing: 4) {
                Text(fact.title).font(.headline)
                Text(fact.summary).font(.subheadline).foregroundStyle(Color.quiet)
                if let badge = fact.badgeLabel, !badge.isEmpty {
                    Text(badge).font(.footnote.weight(.medium))
                }
            }
        }
        .fixedSize(horizontal: false, vertical: true)
        .padding(.vertical, 8)
    }
}

/// Fit the projected GPS trace without stretching it or loading map tiles.
struct RoutePreview: View {
    let coordinates: [CLLocationCoordinate2D]

    var body: some View {
        Canvas { context, size in
            let points = coordinates.map(MKMapPoint.init)
            guard let start = points.first else { return }
            let bounds = points.reduce(MKMapRect.null) { rect, point in
                rect.union(MKMapRect(origin: point, size: MKMapSize(width: 0, height: 0)))
            }
            // Canvas clips at its edge; leave room for the start marker and line width.
            let inset: CGFloat = 4
            let scale = min((size.width - inset * 2) / max(bounds.width, 1), (size.height - inset * 2) / max(bounds.height, 1))
            func project(_ point: MKMapPoint) -> CGPoint {
                CGPoint(x: size.width / 2 + (point.x - bounds.midX) * scale,
                        y: size.height / 2 + (point.y - bounds.midY) * scale)
            }

            var route = Path()
            route.addLines(points.map(project))
            context.stroke(route, with: .color(.primary),
                           style: StrokeStyle(lineWidth: 2, lineCap: .round, lineJoin: .round))
            let origin = project(start)
            let marker = CGRect(x: origin.x - 3.5, y: origin.y - 3.5, width: 7, height: 7)
            context.fill(Path(ellipseIn: marker), with: .color(.primary))
        }
        .padding(10)
        .background(Color.primary.opacity(0.055), in: RoundedRectangle(cornerRadius: 12))
        .accessibilityElement()
    }
}
