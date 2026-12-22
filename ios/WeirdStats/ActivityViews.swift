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
                .foregroundStyle(.secondary)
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
        VStack(alignment: .leading, spacing: 4) {
            Text(fact.title).font(.headline)
            Text(fact.summary).font(.subheadline).foregroundStyle(.secondary)
            if let badge = fact.badgeLabel, !badge.isEmpty {
                Text(badge).font(.footnote.weight(.medium))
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
