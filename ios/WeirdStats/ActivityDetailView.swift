import SwiftUI
import MapKit

struct ActivityDetailView: View {
    let activityID: Int64
    let focusedFactID: String?
    @EnvironmentObject private var app: AppModel
    @StateObject private var state = ActivityDetailModel()
    @State private var selectedFactID: String?
    @State private var isShowingFullMap = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(activityID: Int64, focusedFactID: String? = nil) {
        self.activityID = activityID
        self.focusedFactID = focusedFactID
    }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 24) {
                    if state.isLoading { ProgressView("Loading activity details…").frame(maxWidth: .infinity).padding(40) }
                    if !state.errorMessage.isEmpty {
                        ContentUnavailableView {
                            Label("Couldn’t load activity", systemImage: "exclamationmark.triangle")
                        } description: { Text(state.errorMessage) } actions: {
                            Button("Try again") { Task { await state.load(id: activityID, app: app) } }
                        }
                    }
                    if let detail = state.detail {
                        VStack(alignment: .leading, spacing: 12) {
                            ActivityHeading(activity: detail.activity, showsTime: true)
                            ActivityMetrics(activity: detail.activity)
                        }
                        VStack(alignment: .leading, spacing: 8) { routeSection(detail) }.id("route")
                        factsSection(detail, proxy: proxy)
                        metricsSection(detail)
                        stopsSection(detail)
                        if let pacing = detail.pacing { pacingSection(pacing) }
                    }
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 16)
            }
        }
        .navigationTitle(state.detail.map { "\($0.activity.typeLabel) details" } ?? "Activity details")
        .navigationBarTitleDisplayMode(.inline)
        .task(id: activityID) {
            await state.load(id: activityID, app: app)
            selectedFactID = state.detail?.activity.facts?.first { $0.id == focusedFactID && $0.isMappable }?.id
        }
        .onChange(of: app.detailSessionID) { _, _ in state.cancel() }
        .onDisappear { state.cancel() }
        .refreshable { await state.load(id: activityID, app: app) }
    }

    @ViewBuilder
    private func routeSection(_ detail: MobileActivityDetail) -> some View {
        let coordinates = detail.activity.coordinates
        let selected = detail.activity.facts?.first(where: { $0.id == selectedFactID })
        if coordinates.count > 1 {
            // The inline map never takes touches, so a swipe over it scrolls the page.
            RouteMap(detail: detail, selected: selected)
                .allowsHitTesting(false)
                .frame(height: 280)
                .clipShape(RoundedRectangle(cornerRadius: 12))
                .accessibilityIdentifier("activity-detail-map")
                .contentShape(Rectangle())
                .onTapGesture { isShowingFullMap = true }
                .overlay(alignment: .topTrailing) {
                    Button { isShowingFullMap = true } label: {
                        Image(systemName: "arrow.up.left.and.arrow.down.right")
                            .font(.system(size: 15, weight: .semibold))
                            .frame(width: 36, height: 36)
                            .background(.regularMaterial, in: Circle())
                            .frame(width: 52, height: 52)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Open full-screen map")
                    .accessibilityIdentifier("expand-map")
                }
                .fullScreenCover(isPresented: $isShowingFullMap) {
                    NavigationStack {
                        RouteMap(detail: detail, selected: selected)
                            .accessibilityIdentifier("full-screen-map")
                            .navigationTitle(selected?.title ?? "Route")
                            .navigationBarTitleDisplayMode(.inline)
                            .toolbar {
                                ToolbarItem(placement: .confirmationAction) {
                                    Button("Done") { isShowingFullMap = false }
                                }
                            }
                    }
                }
            if let selected {
                HStack {
                    Label(selected.title, systemImage: selected.symbol)
                        .font(.subheadline.weight(.medium))
                        .accessibilityIdentifier("mapped-fact")
                    Spacer()
                    Button("Show whole route") { selectedFactID = nil }
                        .buttonStyle(.bordered)
                        .controlSize(.small)
                }
            }
        } else {
            Text(detail.activity.routeMessage).font(.subheadline).foregroundStyle(Color.quiet)
        }
    }

    private func metricsSection(_ detail: MobileActivityDetail) -> some View {
        VStack(spacing: 12) {
            // Newer servers put speed and power in the heading instead.
            if detail.activity.speed == nil, let label = detail.paceLabel, let value = detail.paceValue { row(label, value + " " + (detail.paceUnit ?? "")) }
            if let hr = detail.averageHeartRate { row("Average heart rate", "\(hr.formatted(.number.precision(.fractionLength(0)))) bpm") }
            if detail.activity.power == nil, let power = detail.averagePower { row("Average power", "\(power.formatted(.number.precision(.fractionLength(0)))) W") }
        }
    }

    private func row(_ label: String, _ value: String) -> some View {
        LabeledContent {
            Text(value).monospacedDigit().foregroundStyle(Color.primary)
        } label: {
            Text(label).foregroundStyle(Color.quiet)
        }
    }

    private func factsSection(_ detail: MobileActivityDetail, proxy: ScrollViewProxy) -> some View {
        let hasRoute = detail.activity.coordinates.count > 1
        // The Stops section below already covers the stop summary.
        let facts = (detail.activity.facts ?? []).filter { $0.id != MobileFact.stopSummaryID || detail.stops.isEmpty }
        return VStack(alignment: .leading, spacing: 4) {
            SectionHeading(title: "Facts")
            if facts.isEmpty {
                Text(detail.activity.factsStatus == "pending" ? "Facts are waiting for server processing." : "No facts were detected for this activity.")
                    .font(.subheadline).foregroundStyle(Color.quiet)
            }
            ForEach(facts) { fact in
                if fact.id != facts.first?.id { Divider() }
                if hasRoute && fact.isMappable {
                    let selected = selectedFactID == fact.id
                    Button {
                        selectedFactID = selected ? nil : fact.id
                        if !selected {
                            withAnimation(reduceMotion ? nil : .default) { proxy.scrollTo("route", anchor: .top) }
                        }
                    } label: {
                        HStack(spacing: 12) {
                            FactRow(fact: fact).frame(maxWidth: .infinity, alignment: .leading)
                            Image(systemName: selected ? "map.fill" : "map")
                                .foregroundStyle(selected ? fact.tint : Color.quiet)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityElement(children: .combine)
                    .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
                    .accessibilityHint(selected ? "Shows the whole route again" : "Shows this on the map")
                    .accessibilityIdentifier("detail-fact-\(fact.id)")
                } else {
                    FactRow(fact: fact)
                }
            }
        }
    }

    private func stopsSection(_ detail: MobileActivityDetail) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            SectionHeading(title: "Stops")
            Text(stopTotals(detail)).font(.subheadline).foregroundStyle(Color.quiet)
                .fixedSize(horizontal: false, vertical: true)
            ForEach(Array(detail.stops.enumerated()), id: \.offset) { index, stop in
                if index > 0 { Divider() }
                VStack(alignment: .leading, spacing: 6) {
                    HStack(alignment: .firstTextBaseline) {
                        Text("Stop \(index + 1)").font(.headline)
                        Text(stop.duration).font(.body.monospacedDigit())
                        Spacer()
                        Text("+\(Duration.seconds(stop.startSeconds).formatted(.time(pattern: .hourMinuteSecond)))").font(.subheadline.monospacedDigit()).foregroundStyle(Color.quiet)
                    }
                    let tags = [stop.hasTrafficLight ? "Traffic light" : nil,
                                stop.hasRoadCrossing ? (stop.crossingRoad.map { "Road crossing · \($0)" } ?? "Road crossing") : nil].compactMap { $0 }
                    if !tags.isEmpty { Text(tags.joined(separator: " · ")).font(.subheadline).foregroundStyle(Color.quiet) }
                }
                .padding(.vertical, 12)
                .accessibilityElement(children: .combine)
                .accessibilityLabel("Stop \(index + 1), \(stop.duration)")
            }
        }
    }

    private func stopTotals(_ detail: MobileActivityDetail) -> String {
        guard detail.statsStatus == "available" else { return "Stop analysis is waiting for processing." }
        let activity = detail.activity
        guard activity.stopCount > 0 else { return "No stops on this activity." }
        var parts = [activity.stopCount == 1 ? "1 stop" : "\(activity.stopCount) stops"]
        if let total = detail.stopTotal { parts.append("\(total) in total") }
        if activity.lightStops > 0 { parts.append("\(activity.lightStops) at traffic lights") }
        if activity.roadCrossings > 0 { parts.append(activity.roadCrossings == 1 ? "1 road crossing" : "\(activity.roadCrossings) road crossings") }
        return parts.joined(separator: " · ")
    }

    private func pacingSection(_ pacing: MobilePacing) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            SectionHeading(title: "Splits")
            Text("Split times include pauses.")
                .font(.subheadline).foregroundStyle(Color.quiet).padding(.vertical, 8)
            if !pacing.fastestFiveKM.isEmpty { row("Fastest 5 km", pacing.fastestFiveKM) }
            if !pacing.finishChange.isEmpty {
                Text(pacing.finishChange).font(.headline).padding(.top, 10)
                Text(pacing.finishDetail).font(.subheadline).foregroundStyle(Color.quiet)
            }
            ForEach(Array((pacing.splits ?? []).enumerated()), id: \.offset) { index, split in
                if index > 0 { Divider() }
                VStack(alignment: .leading, spacing: 6) {
                    HStack(alignment: .firstTextBaseline) {
                        Text(split.label).font(.headline)
                        Spacer()
                        if split.fastest { Text("Fastest").font(.subheadline.weight(.medium)) }
                    }
                    Text("\(split.distance) · \(split.duration) · \(split.speed)").monospacedDigit()
                    if split.hasPower { Text(split.power).font(.subheadline).foregroundStyle(Color.quiet) }
                    if split.hasHeartRate { Text(split.heartRate).font(.subheadline).foregroundStyle(Color.quiet) }
                }
                .padding(.vertical, 12)
            }
        }
    }
}

private struct StopMarker: View {
    let number: Int
    @ScaledMetric(relativeTo: .caption) private var size = 18

    var body: some View {
        // Scales with text size, but stays small enough not to hide the route.
        let diameter = min(size, 32)
        Text("\(number)")
            .font(.system(size: diameter * 0.58, weight: .semibold))
            .foregroundStyle(Color(uiColor: .systemBackground))
            .frame(width: diameter, height: diameter)
            .background(Color.primary, in: Circle())
    }
}

/// The route with either its numbered stops or one selected fact, zoomed to that fact.
private struct RouteMap: View {
    let detail: MobileActivityDetail
    let selected: MobileFact?
    @State private var position: MapCameraPosition = .automatic
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let coordinates = detail.activity.coordinates
        Map(position: $position) {
            MapPolyline(coordinates: coordinates)
                .stroke(selected == nil ? Color.primary : Color.secondary,
                        style: StrokeStyle(lineWidth: 3, lineCap: .round, lineJoin: .round))
            Annotation("Start", coordinate: coordinates[0]) {
                Circle().fill(Color.primary).frame(width: 10, height: 10).overlay(Circle().stroke(Color(uiColor: .systemBackground), lineWidth: 1.5))
            }
            .annotationTitles(.hidden)
            Annotation("Finish", coordinate: coordinates[coordinates.count - 1]) {
                Rectangle().stroke(Color.primary, lineWidth: 2).background(Color(uiColor: .systemBackground)).frame(width: 10, height: 10)
            }
            .annotationTitles(.hidden)
            if let selected {
                let path = selected.pathCoordinates
                if path.count > 1 {
                    MapPolyline(coordinates: path)
                        .stroke(Color(uiColor: .systemBackground), style: StrokeStyle(lineWidth: 10, lineCap: .round))
                    MapPolyline(coordinates: path)
                        .stroke(selected.tint, style: StrokeStyle(lineWidth: 6, lineCap: .round))
                }
                ForEach(Array(selected.validPoints.enumerated()), id: \.offset) { _, point in
                    Annotation(point.label ?? selected.title, coordinate: CLLocationCoordinate2D(latitude: point.lat, longitude: point.lon)) {
                        Circle().fill(Color(uiColor: .systemBackground))
                            .overlay(Circle().stroke(selected.tint, lineWidth: 3))
                            .frame(width: 14, height: 14)
                    }
                }
            }
            // Fact markers often sit on top of stops, so show one set at a time.
            ForEach(Array((selected == nil ? detail.stops : []).enumerated()), id: \.offset) { index, stop in
                if RoutePoint(lat: stop.lat, lon: stop.lon).isValid {
                    Annotation("Stop \(index + 1)", coordinate: CLLocationCoordinate2D(latitude: stop.lat, longitude: stop.lon)) {
                        StopMarker(number: index + 1)
                            .accessibilityLabel("Stop \(index + 1), \(stop.duration)")
                    }
                    .annotationTitles(.hidden)
                }
            }
        }
        .mapStyle(.standard(elevation: .flat, emphasis: .muted, pointsOfInterest: .excludingAll, showsTraffic: false))
        // Grey until a fact is selected; the filter would also grey out the fact.
        .grayscale(selected == nil ? 1 : 0)
        .onAppear { position = selected?.cameraPosition ?? .automatic }
        .onChange(of: selected?.id) { _, _ in
            withAnimation(reduceMotion ? nil : .default) { position = selected?.cameraPosition ?? .automatic }
        }
    }
}

private extension MobileFact {
    var pathCoordinates: [CLLocationCoordinate2D] {
        (path ?? []).filter(\.isValid).map { CLLocationCoordinate2D(latitude: $0.lat, longitude: $0.lon) }
    }

    var validPoints: [FactPoint] {
        (points ?? []).filter { RoutePoint(lat: $0.lat, lon: $0.lon).isValid }
    }

    /// Fits the fact with room around it, and never closer than about 600 m across.
    var cameraPosition: MapCameraPosition {
        let coordinates = pathCoordinates + validPoints.map { CLLocationCoordinate2D(latitude: $0.lat, longitude: $0.lon) }
        guard let first = coordinates.first else { return .automatic }
        let bounds = coordinates.map(MKMapPoint.init).reduce(MKMapRect.null) { rect, point in
            rect.union(MKMapRect(origin: point, size: MKMapSize(width: 0, height: 0)))
        }
        let minimum = 600 * MKMapPointsPerMeterAtLatitude(first.latitude)
        let width = max(bounds.width * 1.5, minimum)
        let height = max(bounds.height * 1.5, minimum)
        return .rect(MKMapRect(x: bounds.midX - width / 2, y: bounds.midY - height / 2, width: width, height: height))
    }

    var isMappable: Bool { pathCoordinates.count > 1 || !validPoints.isEmpty }
}
