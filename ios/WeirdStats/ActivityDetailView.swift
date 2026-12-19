import SwiftUI
import MapKit

struct ActivityDetailView: View {
    let activityID: Int64
    let focusedFactID: String?
    @EnvironmentObject private var app: AppModel
    @StateObject private var state = ActivityDetailModel()
    @State private var selectedFactID: String?
    @State private var cameraTick = 0

    init(activityID: Int64, focusedFactID: String? = nil) {
        self.activityID = activityID
        self.focusedFactID = focusedFactID
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 34) {
                if state.isLoading { ProgressView("Loading ride details…").frame(maxWidth: .infinity).padding(40) }
                if !state.errorMessage.isEmpty {
                    ContentUnavailableView {
                        Label("Couldn’t load activity", systemImage: "exclamationmark.triangle")
                    } description: { Text(state.errorMessage) } actions: {
                        Button("Try again") { Task { await state.load(id: activityID, app: app) } }
                    }
                }
                if let detail = state.detail {
                    VStack(alignment: .leading, spacing: 12) {
                        Slate("\(detail.activity.typeLabel) · \(formattedDate(detail.activity.startTime))")
                        Text(detail.activity.name).font(Noir.title(.largeTitle)).foregroundStyle(Noir.ink)
                            .fixedSize(horizontal: false, vertical: true)
                        if let anomaly = detail.activity.anomaly { AnomalyTag(title: anomaly.fact.title, grade: anomaly.grade) }
                    }
                    routeSection(detail)
                    metricsSection(detail)
                    factsSection(detail)
                    stopsSection(detail)
                    if let pacing = detail.pacing { pacingSection(pacing) }
                }
            }.padding(.horizontal, 20).padding(.vertical, 16)
        }
        .background(Noir.paper.ignoresSafeArea())
        .toolbarBackground(Noir.paper, for: .navigationBar)
        .navigationTitle("Ride details")
        .navigationBarTitleDisplayMode(.inline)
        .task(id: activityID) {
            selectedFactID = focusedFactID
            await state.load(id: activityID, app: app)
        }
        .onChange(of: app.detailSessionID) { _, _ in state.cancel() }
        .onDisappear { state.cancel() }
        .refreshable { await state.load(id: activityID, app: app) }
    }

    private func formattedDate(_ raw: String) -> String {
        guard let date = ISO8601DateFormatter().date(from: raw) else { return raw }
        return date.formatted(date: .complete, time: .shortened)
    }

    private func routeSection(_ detail: MobileActivityDetail) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            let coordinates = (detail.activity.route ?? []).filter(\.isValid).map { CLLocationCoordinate2D(latitude: $0.lat, longitude: $0.lon) }
            let selected = detail.activity.facts?.first(where: { $0.id == selectedFactID })
            if coordinates.count > 1 {
                MapReader { proxy in
                    ZStack {
                        // The map itself is pure monochrome; only the overlay may carry colour.
                        Map {
                            MapPolyline(coordinates: coordinates).stroke(Noir.ink, style: StrokeStyle(lineWidth: 2.5, lineCap: .round, lineJoin: .round))
                            Annotation("Start", coordinate: coordinates[0]) {
                                Circle().fill(Noir.ink).frame(width: 10, height: 10).overlay(Circle().stroke(Noir.paper, lineWidth: 1.5))
                            }
                            Annotation("Finish", coordinate: coordinates[coordinates.count - 1]) {
                                Rectangle().stroke(Noir.ink, lineWidth: 2).background(Noir.paper).frame(width: 10, height: 10)
                            }
                            if let selected, Anomaly.of(selected) == nil {
                                let path = (selected.path ?? []).filter(\.isValid).map { CLLocationCoordinate2D(latitude: $0.lat, longitude: $0.lon) }
                                if path.count > 1 { MapPolyline(coordinates: path).stroke(Noir.ink, style: StrokeStyle(lineWidth: 7, lineCap: .round)) }
                                ForEach(Array((selected.points ?? []).enumerated()), id: \.offset) { _, point in
                                    if RoutePoint(lat: point.lat, lon: point.lon).isValid {
                                        Annotation(point.label ?? selected.title, coordinate: CLLocationCoordinate2D(latitude: point.lat, longitude: point.lon)) {
                                            Circle().stroke(Noir.ink, lineWidth: 2).frame(width: 14, height: 14)
                                        }
                                    }
                                }
                            }
                            ForEach(Array(detail.stops.enumerated()), id: \.offset) { index, stop in
                                if RoutePoint(lat: stop.lat, lon: stop.lon).isValid {
                                    Annotation("Stop \(index + 1)", coordinate: CLLocationCoordinate2D(latitude: stop.lat, longitude: stop.lon)) {
                                        Text("\(index + 1)").font(.system(size: 9, weight: .semibold, design: .monospaced))
                                            .foregroundStyle(Noir.paper).frame(width: 16, height: 16).background(Noir.ink, in: Circle())
                                            .accessibilityLabel("Stop \(index + 1), \(stop.duration)")
                                    }
                                }
                            }
                        }
                        .mapStyle(.standard(elevation: .flat, emphasis: .muted, pointsOfInterest: .excludingAll, showsTraffic: false))
                        .grayscale(1)
                        .contrast(1.15)
                        .onMapCameraChange(frequency: .continuous) { cameraTick &+= 1 }

                        if let selected, let grade = Anomaly.of(selected) {
                            AnomalyMark(fact: selected, grade: grade) { proxy.convert($0, to: .local) }
                                .id(cameraTick)
                        }
                    }
                }
                .frame(height: 360)
                .overlay(Rectangle().stroke(Noir.hairline, lineWidth: 0.5))
                .accessibilityIdentifier("activity-detail-map")
                Slate("Pinch to zoom · tap a fact to light it up", color: Noir.inkFaint)
            } else {
                ContentUnavailableView(detail.activity.type.lowercased().contains("virtual") ? "Virtual activity · no outdoor GPS route" : "No GPS route recorded", systemImage: "map", description: Text("Metrics and detected facts are still available when recorded."))
                    .foregroundStyle(Noir.inkSoft)
            }
        }
    }

    private func metricsSection(_ detail: MobileActivityDetail) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            NoirHeader(kicker: "I", title: "The activity")
            HStack(alignment: .firstTextBaseline, spacing: 18) {
                Text(detail.activity.distance).font(Noir.figure(.largeTitle)).foregroundStyle(Noir.ink)
                Text(detail.activity.duration).font(Noir.figure(.title2)).foregroundStyle(Noir.inkSoft)
            }.lineLimit(1).minimumScaleFactor(0.6)
            VStack(spacing: 0) {
                if let label = detail.paceLabel, let value = detail.paceValue { row(label, value + " " + (detail.paceUnit ?? "")) }
                if let hr = detail.averageHeartRate { row("Average heart rate", "\(hr.formatted(.number.precision(.fractionLength(0)))) bpm") }
                if let power = detail.averagePower { row("Average power", "\(power.formatted(.number.precision(.fractionLength(0)))) W") }
                if detail.statsStatus == "available" {
                    row("Stops", String(detail.activity.stopCount))
                    if let total = detail.stopTotal { row("Stopped time", total) }
                    row("Traffic-light stops", String(detail.activity.lightStops))
                    row("Road crossings", String(detail.activity.roadCrossings))
                }
            }
            if detail.statsStatus != "available" { Slate("Stop analysis is waiting for processing.", color: Noir.inkFaint) }
        }
    }

    private func row(_ label: String, _ value: String) -> some View {
        VStack(spacing: 0) {
            HStack(alignment: .firstTextBaseline) {
                Slate(label)
                Spacer(minLength: 12)
                Text(value).font(.system(.body, design: .serif).monospacedDigit()).foregroundStyle(Noir.ink)
            }
            .padding(.vertical, 11)
            Hairline()
        }
        .accessibilityElement(children: .combine)
    }

    private func factsSection(_ detail: MobileActivityDetail) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            NoirHeader(kicker: "II", title: "What we noticed")
            if (detail.activity.facts ?? []).isEmpty {
                Text(detail.activity.factsStatus == "pending" ? "Facts are waiting for server processing." : "No facts were detected for this activity.")
                    .font(Noir.body).foregroundStyle(Noir.inkSoft).padding(.top, 8)
            }
            ForEach(detail.activity.facts ?? []) { fact in
                let grade = Anomaly.of(fact)
                let isSelected = selectedFactID == fact.id
                let mappable = !(fact.path ?? []).isEmpty || !(fact.points ?? []).isEmpty
                Button { withAnimation(.easeInOut(duration: 0.35)) { selectedFactID = isSelected ? nil : fact.id } } label: {
                    HStack(alignment: .top, spacing: 14) {
                        Rectangle()
                            .fill(grade.map { AnyShapeStyle($0.diagonal) } ?? AnyShapeStyle(isSelected ? Noir.ink : Noir.hairline))
                            .frame(width: isSelected || grade != nil ? 2 : 0.5)
                        VStack(alignment: .leading, spacing: 8) {
                            HStack(alignment: .firstTextBaseline) {
                                Text(fact.title).font(Noir.title(.title3)).foregroundStyle(Noir.ink)
                                Spacer()
                                if let badge = fact.badgeLabel {
                                    if let grade { Text(badge.uppercased()).font(Noir.caption).tracking(1.2).foregroundStyle(grade.gradient) }
                                    else { Slate(badge) }
                                }
                            }
                            Text(fact.summary).font(Noir.body).foregroundStyle(Noir.ink.opacity(0.85))
                                .fixedSize(horizontal: false, vertical: true)
                            if mappable { Slate(isSelected ? "● On the map" : "○ Show on map", color: isSelected ? Noir.ink : Noir.inkFaint) }
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 14)
                    .background {
                        if isSelected, let grade { grade.diagonal.opacity(0.08) }
                    }
                    .contentShape(Rectangle())
                }.buttonStyle(.plain)
                Hairline()
            }
        }
    }

    private func stopsSection(_ detail: MobileActivityDetail) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            NoirHeader(kicker: "III", title: "Stops")
            if detail.stops.isEmpty {
                Text(detail.statsStatus == "available" ? "No stored stops for this activity." : "Stop details are not processed yet.")
                    .font(Noir.body).foregroundStyle(Noir.inkSoft).padding(.top, 8)
            }
            ForEach(Array(detail.stops.enumerated()), id: \.offset) { index, stop in
                VStack(alignment: .leading, spacing: 6) {
                    HStack(alignment: .firstTextBaseline) {
                        Text(String(format: "%02d", index + 1)).font(.system(.title3, design: .monospaced)).foregroundStyle(Noir.inkFaint)
                        Text(stop.duration).font(Noir.figure(.title3)).foregroundStyle(Noir.ink)
                        Spacer()
                        Slate("+\(Duration.seconds(stop.startSeconds).formatted(.time(pattern: .hourMinuteSecond)))")
                    }
                    let tags = [stop.hasTrafficLight ? "Traffic light" : nil,
                                stop.hasRoadCrossing ? (stop.crossingRoad.map { "Road crossing · \($0)" } ?? "Road crossing") : nil].compactMap { $0 }
                    if !tags.isEmpty { Slate(tags.joined(separator: " · ")) }
                }
                .padding(.vertical, 12)
                .accessibilityElement(children: .combine)
                .accessibilityLabel("Stop \(index + 1), \(stop.duration)")
                Hairline()
            }
        }
    }

    private func pacingSection(_ pacing: MobilePacing) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            NoirHeader(kicker: "IV", title: "Splits")
            Text("Calculated from the same stored GPS trace as the website. Split durations include pauses.")
                .font(Noir.body).foregroundStyle(Noir.inkSoft).padding(.vertical, 8)
            if !pacing.fastestFiveKM.isEmpty { row("Fastest 5 km", pacing.fastestFiveKM) }
            if !pacing.finishChange.isEmpty {
                Text(pacing.finishChange).font(Noir.title(.headline)).foregroundStyle(Noir.ink).padding(.top, 10)
                Text(pacing.finishDetail).font(Noir.body).foregroundStyle(Noir.inkSoft)
            }
            ForEach(Array((pacing.splits ?? []).enumerated()), id: \.offset) { _, split in
                VStack(alignment: .leading, spacing: 6) {
                    HStack(alignment: .firstTextBaseline) {
                        Text(split.label).font(Noir.title(.headline)).foregroundStyle(Noir.ink)
                        Spacer()
                        if split.fastest { Slate("Fastest", color: Noir.ink) }
                    }
                    Slate("\(split.distance) · \(split.duration) · \(split.speed)")
                    if split.hasPower { Slate(split.power, color: Noir.inkFaint) }
                    if split.hasHeartRate { Slate(split.heartRate, color: Noir.inkFaint) }
                }
                .padding(.vertical, 12)
                .overlay(alignment: .leading) { if split.fastest { Rectangle().fill(Noir.ink).frame(width: 2).offset(x: -10) } }
                Hairline()
            }
        }
    }
}
