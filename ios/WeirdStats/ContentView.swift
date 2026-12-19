import SwiftUI
import MapKit

struct ContentView: View {
    @EnvironmentObject private var model: AppModel
    @AppStorage("weirdstats.selected-tab") private var selectedTab = "activities"

    var body: some View {
        if model.isSignedIn {
            TabView(selection: $selectedTab) {
                NavigationStack { ActivitiesView() }
                    .tabItem { Label("Activities", systemImage: "figure.run") }.tag("activities")
                NavigationStack { YearView() }
                    .tabItem { Label("Year", systemImage: "square.grid.3x3.fill") }.tag("year")
                NavigationStack { FactsView() }
                    .tabItem { Label("Facts", systemImage: "sparkles") }.tag("facts")
                NavigationStack { ProfileView() }
                    .tabItem { Label("Profile", systemImage: "person.crop.circle") }.tag("profile")
            }
            .tint(Noir.ink)
            .toolbarBackground(Noir.paper, for: .tabBar)
        } else {
            NavigationStack { WelcomeView().toolbar(.hidden, for: .navigationBar) }
        }
    }
}

private struct ActivitiesView: View {
    @EnvironmentObject private var model: AppModel
    private var isBusy: Bool { model.isLoading || model.isSyncing }

    var body: some View {
        GeometryReader { geometry in
            ScrollView {
                if model.activities.isEmpty {
                    VStack(spacing: 16) {
                        if let failure = model.activityFailure {
                            ContentUnavailableView {
                                Label(failure.title, systemImage: failure.systemImage)
                            } description: {
                                Text(failure.detail)
                            } actions: {
                                retryButton(failure)
                            }
                        } else if model.isLoading {
                            ProgressView("Loading activities…")
                        } else {
                            ContentUnavailableView("No activities yet", systemImage: "figure.run", description: Text("Imported Strava activities will appear here. Check import progress in Profile."))
                        }
                    }
                    .frame(maxWidth: .infinity)
                    .frame(minHeight: geometry.size.height)
                } else {
                    LazyVStack(spacing: 0) {
                        if let failure = model.activityFailure {
                            VStack(alignment: .leading, spacing: 8) {
                                Label(failure.title, systemImage: failure.systemImage).font(.subheadline.weight(.semibold))
                                Text("\(failure.detail) Your loaded activities are still available.")
                                    .font(.subheadline).foregroundStyle(.secondary)
                                    .fixedSize(horizontal: false, vertical: true)
                                retryButton(failure).buttonStyle(.bordered)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(16)
                            .overlay(Rectangle().stroke(Noir.ink, lineWidth: 0.75))
                            .padding(.vertical, 12)

                        }
                        ForEach(model.activities) { activity in
                            NavigationLink { ActivityDetailView(activityID: activity.id) } label: { ActivityCard(activity: activity) }
                                .buttonStyle(.plain)
                                .accessibilityIdentifier("activity-card-\(activity.id)")
                            Hairline()
                        }
                        if model.nextCursor != nil {
                            Button { Task { await model.loadMore() } } label: {
                                Slate("Load older activities", color: Noir.ink).padding(.vertical, 28).frame(maxWidth: .infinity)
                            }.buttonStyle(.plain).disabled(isBusy)
                        }
                    }.padding(.horizontal, 20)
                }
            }
            .background(Noir.paper.ignoresSafeArea())
            // SwiftUI can cancel its refresh task when published loading state redraws
            // the scroll content. Await an independent task; model guards still dedupe
            // reads and fence completion after sign-out/account replacement.
            .refreshable { await Task { await model.refresh() }.value }
        }
        .navigationTitle("Activities")
        .navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(Noir.paper, for: .navigationBar)
    }

    private func retryButton(_ failure: ActivityRefreshFailure) -> some View {
        Button { Task { await model.retryActivityFailure() } } label: {
            Text(isBusy ? "Trying again…" : failure.retryTitle)
                .frame(minHeight: 44).padding(.horizontal, 16)
        }
        .buttonStyle(.borderedProminent)
        .tint(Noir.ink)
        .disabled(isBusy)
        .accessibilityIdentifier("activity-refresh-retry")
    }
}

private struct ActivityCard: View {
    let activity: MobileActivity

    private var coordinates: [CLLocationCoordinate2D] {
        (activity.route ?? []).filter(\.isValid).map { CLLocationCoordinate2D(latitude: $0.lat, longitude: $0.lon) }
    }
    private var anomaly: (fact: MobileFact, grade: Anomaly)? { activity.anomaly }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 10) {
                Slate("\(activity.typeLabel) · \(activity.startTime.prefix(10))")
                Spacer(minLength: 8)
                Slate("Nº \(activity.id % 10_000)", color: Noir.inkFaint)
            }
            .padding(.bottom, 10)

            RoutePreview(activity: activity, coordinates: coordinates, anomaly: anomaly)
                .aspectRatio(1.85, contentMode: .fit)
                .clipShape(Rectangle())
                .overlay(Rectangle().stroke(Noir.hairline, lineWidth: 0.5))
                .overlay(alignment: .bottom) {
                    if let anomaly { Rectangle().fill(anomaly.grade.gradient).frame(height: 2) }
                }

            Text(activity.name).font(Noir.title(.title2)).foregroundStyle(Noir.ink)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 16)

            if let anomaly {
                AnomalyTag(title: anomaly.fact.title, grade: anomaly.grade).padding(.top, 8)
            }

            HStack(alignment: .firstTextBaseline, spacing: 18) {
                Text(activity.distance).font(Noir.figure(.title)).foregroundStyle(Noir.ink)
                Text(activity.duration).font(Noir.figure(.title3)).foregroundStyle(Noir.inkSoft)
                Spacer(minLength: 0)
            }
            .lineLimit(1).minimumScaleFactor(0.7)
            .padding(.top, 14)

            Hairline().padding(.vertical, 12)

            HStack(spacing: 16) {
                Slate("\(activity.stopCount) stops")
                Slate("\(activity.detectedFactCount) facts")
                Spacer(minLength: 0)
                if let label = activity.processingLabel {
                    Slate((activity.processingStatus?.hasSuffix("error") == true ? "✕ " : "… ") + label, color: Noir.inkFaint)
                }
            }
        }
        .padding(.vertical, 22)
        .contentShape(Rectangle())
    }
}

private struct RoutePreview: View {
    let activity: MobileActivity
    let coordinates: [CLLocationCoordinate2D]
    let anomaly: (fact: MobileFact, grade: Anomaly)?

    var body: some View {
        if coordinates.count > 1 {
            RouteStill(coordinates: coordinates, anomaly: anomaly)
                .accessibilityElement()
                .accessibilityLabel("GPS route for \(activity.name)")
        } else {
            ZStack {
                Noir.paperRaised
                Grain().opacity(0.06).blendMode(.overlay)
                VStack(spacing: 10) {
                    Rectangle().fill(Noir.inkFaint).frame(width: 28, height: 0.5)
                    Slate(placeholder, color: Noir.inkFaint).multilineTextAlignment(.center)
                    Rectangle().fill(Noir.inkFaint).frame(width: 28, height: 0.5)
                }.padding(.horizontal, 24)
            }
        }
    }
    private var placeholder: String {
        if activity.routeStatus == "error" { return "Route could not be loaded. Pull to refresh." }
        if activity.routeStatus == nil { return "Route preview unavailable on this server." }
        if activity.type.lowercased().contains("virtual") { return "Virtual activity · no outdoor GPS route" }
        if let status = activity.gpsStatus, !status.isEmpty { return "No GPS route · \(status)" }
        return "No GPS route recorded"
    }
}

// Presentation only: keep the server's effort, tooltips and range flags unchanged.
// Gregorian UTC date components avoid device timezone/DST and calendar drift.
struct YearCalendarMonth: Identifiable {
    struct Cell: Identifiable {
        let id: Int
        let date: String?
        let number: Int?
        let day: HistoryDay?
    }
    let id: Int
    let title: String
    let cells: [Cell]

    static func make(year: Int, days: [HistoryDay]) -> [YearCalendarMonth] {
        var calendar = Calendar(identifier: .gregorian)
        calendar.locale = Locale.current
        calendar.timeZone = TimeZone(secondsFromGMT: 0)!
        let stored = Dictionary(days.map { ($0.date, $0) }, uniquingKeysWith: { first, _ in first })
        return (1...12).map { month in
            let start = calendar.date(from: DateComponents(year: year, month: month, day: 1))!
            let count = calendar.range(of: .day, in: .month, for: start)!.count
            let offset = (calendar.component(.weekday, from: start) + 5) % 7
            let cellCount = ((offset + count + 6) / 7) * 7
            let cells = (0..<cellCount).map { index -> Cell in
                let number = index - offset + 1
                guard (1...count).contains(number) else {
                    return Cell(id: index, date: nil, number: nil, day: nil)
                }
                let date = String(format: "%04d-%02d-%02d", year, month, number)
                return Cell(id: index, date: date, number: number, day: stored[date])
            }
            return YearCalendarMonth(id: month, title: calendar.monthSymbols[month - 1], cells: cells)
        }
    }
}

private struct YearView: View {
    @EnvironmentObject private var model: AppModel
    @AppStorage("weirdstats.selected-year") private var year = Calendar.current.component(.year, from: Date())
    @State private var selectedDay: HistoryDay?
    @ScaledMetric(relativeTo: .body) private var dayHeight = 44
    private let columns = Array(repeating: GridItem(.flexible(minimum: 0), spacing: 4), count: 7)

    private var yearPicker: some View {
        Picker("Year", selection: $year) {
            ForEach(Array(Set(model.years + [year])).sorted(by: >), id: \.self) { Text(String($0)).tag($0) }
        }.pickerStyle(.menu).accessibilityIdentifier("year-picker")
    }

    private func annualTotal(_ history: MobileHistory) -> some View {
        Text("\(history.totalEffort, specifier: "%.1f") effort hours")
            .font(Noir.figure(.headline)).fixedSize(horizontal: false, vertical: true)
            .accessibilityIdentifier("annual-effort")
    }

    var body: some View {
        ScrollView(.vertical) {
            LazyVStack(alignment: .leading, spacing: 24) {
                ViewThatFits(in: .horizontal) {
                    HStack {
                        yearPicker
                        Spacer(minLength: 12)
                        if let history = model.history, history.year == year { annualTotal(history) }
                    }
                    VStack(alignment: .leading, spacing: 8) {
                        yearPicker
                        if let history = model.history, history.year == year { annualTotal(history) }
                    }
                }
                if model.isLoadingHistory && model.history?.year != year { ProgressView("Loading year…").frame(maxWidth: .infinity).padding() }
                if !model.historyError.isEmpty { ErrorNotice(message: model.historyError) { await model.loadHistory(year: year) } }
                if let history = model.history, history.year == year {
                    ForEach(YearCalendarMonth.make(year: year, days: history.days)) { month in
                        VStack(alignment: .leading, spacing: 8) {
                            Text(month.title).font(Noir.title(.title3))
                                .accessibilityAddTraits(.isHeader)
                                .accessibilityIdentifier("year-month-\(month.id)")
                            LazyVGrid(columns: columns, spacing: 4) {
                                ForEach(0..<7) { index in
                                    let weekday = (index + 1) % 7
                                    Text(Calendar(identifier: .gregorian).veryShortWeekdaySymbols[weekday])
                                        .font(.caption).foregroundStyle(.secondary)
                                        .frame(maxWidth: .infinity).lineLimit(1).minimumScaleFactor(0.5)
                                        .accessibilityLabel(Calendar(identifier: .gregorian).weekdaySymbols[weekday])
                                }
                                ForEach(month.cells) { cell in
                                    if let number = cell.number {
                                        Button { selectedDay = cell.day } label: {
                                            Text(String(number)).font(.system(.callout, design: .monospaced))
                                                .lineLimit(1).minimumScaleFactor(0.6)
                                                .frame(maxWidth: .infinity).frame(height: dayHeight)
                                                .foregroundStyle(dayTextColor(cell.day))
                                                .background(dayColor(cell.day), in: Rectangle())
                                                .overlay(Rectangle().stroke(selectedDay?.id == cell.date ? Noir.ink : .clear, lineWidth: 1.5).padding(-2))
                                                .contentShape(Rectangle())
                                        }.buttonStyle(.plain)
                                            .disabled(cell.day == nil)
                                            .accessibilityLabel(cell.day?.tooltip ?? cell.date ?? "")
                                            .accessibilityIdentifier("year-day-\(cell.date ?? "")")
                                    } else {
                                        Color.clear.frame(height: dayHeight).accessibilityHidden(true)
                                    }
                                }
                            }
                            if let selectedDay, month.cells.contains(where: { $0.date == selectedDay.date }) {
                                Text(selectedDay.tooltip).font(.callout)
                                    .fixedSize(horizontal: false, vertical: true)
                                    .accessibilityIdentifier("selected-day-effort")
                            }
                        }
                    }
                } else if !model.isLoadingHistory && model.historyError.isEmpty {
                    ContentUnavailableView("No history loaded", systemImage: "calendar")
                }
            }.padding(.horizontal, 16).padding(.top, 8).padding(.bottom, 88)
        }
        .background(Noir.paper.ignoresSafeArea())
        .accessibilityIdentifier("year-calendar")
        .toolbar(.hidden, for: .navigationBar)
        .task(id: year) { selectedDay = nil; await model.loadHistory(year: year) }
        .refreshable { await Task { await model.loadHistory(year: year) }.value }
    }

    // Effort as exposure: an empty day is bare paper, the hardest days are solid ink.
    private func dayColor(_ day: HistoryDay?) -> Color {
        guard let day, day.inRange else { return Noir.ink.opacity(0.03) }
        return Noir.ink.opacity(day.level == 0 ? 0.07 : min(1, 0.16 + Double(day.level) / 11))
    }

    private func dayTextColor(_ day: HistoryDay?) -> Color {
        guard let day, day.inRange else { return Noir.inkFaint }
        return day.level >= 6 ? Noir.paper : Noir.ink
    }
}

private struct FactsView: View {
    @EnvironmentObject private var model: AppModel
    var body: some View {
        List {
            Section { Text("Real discoveries from your imported activities. Load older activities to grow your collection.").font(.subheadline).foregroundStyle(.secondary) }
            if !model.errorMessage.isEmpty { ErrorNotice(message: model.errorMessage) { await model.refresh() } }
            if model.isLoading && model.activities.isEmpty { ProgressView("Loading facts…") }
            if !model.isLoading && model.activities.allSatisfy({ ($0.facts ?? []).isEmpty }) {
                ContentUnavailableView("No collected facts yet", systemImage: "sparkles", description: Text("Only facts detected by the server appear here. Import or process activities in Profile."))
            }
            ForEach(model.activities.filter { !($0.facts ?? []).isEmpty }) { activity in
                Section(activity.name) {
                    ForEach(activity.facts ?? []) { fact in
                        NavigationLink { ActivityDetailView(activityID: activity.id, focusedFactID: fact.id) } label: {
                            FactRow(fact: fact, date: String(activity.startTime.prefix(10)))
                        }.accessibilityIdentifier("activity-fact-\(activity.id)-\(fact.id)")
                    }
                }
            }
            if model.activities.contains(where: { $0.factsStatus == "error" }) { Text("Some facts could not be loaded. Pull to refresh.").foregroundStyle(.red) }
            if model.activities.contains(where: { $0.factsStatus == "pending" }) { Text("Some activities are still waiting for fact processing. Check Profile for import status.").font(.caption).foregroundStyle(.secondary) }
            if model.activities.contains(where: { $0.factsStatus == nil }) { Text("This server does not provide collected facts yet. A backend update is required.").font(.caption).foregroundStyle(.secondary) }
            if model.nextCursor != nil { Button("Load older activities and facts") { Task { await model.loadMore() } }.disabled(model.isLoading) }
        }.listStyle(.plain).noirScreen().navigationTitle("Facts").refreshable { await Task { await model.refresh() }.value }
    }
}

private struct ProfileView: View {
    @EnvironmentObject private var model: AppModel
    var body: some View {
        List {
            Section("Account") {
                Label(model.athleteName.isEmpty ? "Your Strava account" : model.athleteName, systemImage: "person.crop.circle.fill")
                LabeledContent("Backend", value: model.serverURLText).font(.caption)
            }
            Section("Activity import") {
                Button("Sync with Strava") { Task { await model.syncWithStrava() } }.disabled(model.isSyncing || model.isLoading)
                Text("Sync checks Strava for missing activities.").font(.caption).foregroundStyle(.secondary)
                if model.isSyncing { ProgressView("Requesting Strava sync…") }
                if let sync = model.syncStatus {
                    Text(sync.message)
                    Text("\(sync.completed) imported and analyzed · \(sync.pending) waiting").foregroundStyle(.secondary)
                    Text("\(sync.failed) import failures · \(sync.blocked) import blocked").font(.caption)
                    if sync.mapFailed + sync.mapBlocked > 0 { Text("\(sync.mapFailed + sync.mapBlocked) optional map details unavailable").font(.caption) }
                    if sync.publishingFailed + sync.publishingBlocked > 0 { Text("\(sync.publishingFailed + sync.publishingBlocked) publishing updates need attention").font(.caption) }
                    if let next = sync.nextRunAt { Text("Next attempt: \(Date(timeIntervalSince1970: TimeInterval(next)).formatted())").font(.caption) }
                    ForEach(sync.errors) { error in Text("\(error.message) Reference #\(error.jobID)").font(.caption) }
                    if sync.blocked + sync.publishingBlocked + sync.mapBlocked > 0 { Button("Reconnect Strava") { Task { await model.signIn() } }.disabled(model.isAuthenticating) }
                    if sync.canRetryWork { Button("Retry failed work") { Task { await model.retryActivities() } } }
                }
            }
            if !model.errorMessage.isEmpty { Section("Connection") { ErrorNotice(message: model.errorMessage) { await model.refresh() } } }
            Section { Button("Sign Out", role: .destructive) { model.signOut() } }
        }.noirScreen().navigationTitle("Profile").refreshable { await Task { await model.refresh() }.value }
    }
}

private struct FactRow: View {
    let fact: MobileFact
    let date: String
    var body: some View {
        let grade = Anomaly.of(fact)
        HStack(alignment: .top, spacing: 12) {
            Rectangle().fill(grade.map { AnyShapeStyle($0.diagonal) } ?? AnyShapeStyle(Noir.hairline))
                .frame(width: grade == nil ? 0.5 : 2)
            VStack(alignment: .leading, spacing: 6) {
                HStack(alignment: .firstTextBaseline) {
                    Text(fact.title).font(Noir.title(.headline)).foregroundStyle(Noir.ink)
                    Spacer()
                    if let badge = fact.badgeLabel {
                        if let grade { Text(badge.uppercased()).font(Noir.caption).tracking(1.2).foregroundStyle(grade.gradient) }
                        else { Slate(badge) }
                    }
                }
                Text(fact.summary).font(Noir.body).foregroundStyle(Noir.ink.opacity(0.85))
                Slate(date, color: Noir.inkFaint)
            }
        }
        .padding(.vertical, 8)
    }
}

private struct ErrorNotice: View {
    let message: String
    let retry: () async -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label("Couldn’t refresh", systemImage: "exclamationmark.triangle").font(.headline)
            Text(message).font(.caption).fixedSize(horizontal: false, vertical: true)
            Button("Try again") { Task { await retry() } }
        }.foregroundStyle(.red).padding(.vertical, 8)
    }
}
