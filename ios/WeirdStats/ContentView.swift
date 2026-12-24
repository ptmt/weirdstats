import SwiftUI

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
            .tint(Color(uiColor: .label))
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
                            ContentUnavailableView("No activities yet", systemImage: "figure.run", description: Text("Check your Strava import in Profile."))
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
                                    .font(.subheadline).foregroundStyle(Color.quiet)
                                    .fixedSize(horizontal: false, vertical: true)
                                retryButton(failure)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(16)
                            .background(.quaternary, in: RoundedRectangle(cornerRadius: 12))
                            .padding(.vertical, 12)
                        }
                        ForEach(DayGroup.make(model.activities)) { group in
                            Section {
                                ForEach(group.activities) { activity in
                                    if activity.id != group.activities.first?.id { Divider() }
                                    NavigationLink { ActivityDetailView(activityID: activity.id) } label: { ActivityCard(activity: activity) }
                                        .buttonStyle(.plain)
                                        .accessibilityIdentifier("activity-card-\(activity.id)")
                                }
                            } header: {
                                DayHeader(title: group.title)
                            }
                        }
                        if model.nextCursor != nil {
                            Button { Task { await model.loadMore() } } label: {
                                Text("Load older activities").frame(maxWidth: .infinity, minHeight: 32)
                            }.buttonStyle(.bordered).disabled(isBusy).padding(.vertical, 20)
                        }
                    }.padding(.horizontal, 16)
                }
            }
            // SwiftUI can cancel its refresh task when published loading state redraws
            // the scroll content. Await an independent task; model guards still dedupe
            // reads and fence completion after sign-out/account replacement.
            .refreshable { await Task { await model.refresh() }.value }
        }
        .navigationTitle("Activities")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func retryButton(_ failure: ActivityRefreshFailure) -> some View {
        Button { Task { await model.retryActivityFailure() } } label: {
            Text(isBusy ? "Trying again…" : failure.retryTitle)
                .foregroundStyle(Color(uiColor: .systemBackground))
                .frame(minHeight: 44).padding(.horizontal, 16)
        }
        .buttonStyle(.borderedProminent)
        .tint(Color(uiColor: .label))
        .disabled(isBusy)
        .accessibilityIdentifier("activity-refresh-retry")
    }
}

private struct DayHeader: View {
    let title: String

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Color.quiet)
                .accessibilityAddTraits(.isHeader)
                .accessibilityIdentifier("activity-day")
            Divider()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.top, 20)
    }
}

/// The day is named by the list around the card, so the card does not repeat it.
private struct ActivityCard: View {
    let activity: MobileActivity

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    /// Zero counts say nothing, so leave them out.
    private var counts: String? {
        var parts: [String] = []
        if activity.stopCount > 0 { parts.append(activity.stopCount == 1 ? "1 stop" : "\(activity.stopCount) stops") }
        let shown = activity.highlight == nil ? 0 : 1
        let facts = activity.detectedFactCount - shown
        if facts > 0 { parts.append("\(facts) \(shown > 0 ? "more " : "")\(facts == 1 ? "fact" : "facts")") }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    private var statusLine: String? {
        // A virtual activity has no route to miss.
        let isVirtual = activity.type.lowercased().contains("virtual")
        let route = activity.coordinates.count < 2 && !isVirtual ? activity.routeMessage : nil
        let parts = [counts, route].compactMap { $0 }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    var body: some View {
        let coordinates = activity.coordinates
        let layout = dynamicTypeSize.isAccessibilitySize
            ? AnyLayout(VStackLayout(alignment: .leading, spacing: 12))
            : AnyLayout(HStackLayout(alignment: .center, spacing: 16))

        layout {
            VStack(alignment: .leading, spacing: 8) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Image(systemName: activity.typeSymbol)
                        .font(.subheadline)
                        .foregroundStyle(Color.quiet)
                        .accessibilityLabel(activity.typeLabel)
                    SectionHeading(title: activity.name)
                }
                .fixedSize(horizontal: false, vertical: true)
                VStack(alignment: .leading, spacing: 4) {
                    ActivityMetrics(activity: activity)
                    if let fact = activity.highlight {
                        Label {
                            Text(fact.badgeLabel.map { "\(fact.title) · \($0)" } ?? "\(fact.title): \(fact.summary)")
                                .lineLimit(dynamicTypeSize.isAccessibilitySize ? nil : 2)
                        } icon: {
                            Image(systemName: fact.symbol).foregroundStyle(fact.tint)
                        }
                        .font(.subheadline.weight(.medium))
                        .padding(.vertical, 2)
                        .accessibilityIdentifier("activity-highlight-\(activity.id)")
                    }
                    Group {
                        if statusLine != nil || activity.mapStatusSymbol != nil {
                            HStack(alignment: .firstTextBaseline, spacing: 6) {
                                if let statusLine { Text(statusLine) }
                                if let symbol = activity.mapStatusSymbol {
                                    Image(systemName: symbol)
                                        .font(.caption)
                                        .accessibilityLabel(activity.processingLabel ?? "")
                                        .accessibilityIdentifier("map-status-\(activity.id)")
                                }
                            }
                        }
                        if activity.mapStatusSymbol == nil, let label = activity.processingLabel { Text(label) }
                    }
                    .font(.subheadline)
                    .foregroundStyle(Color.quiet)
                }
                .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if coordinates.count > 1 {
                RoutePreview(coordinates: coordinates)
                    .frame(width: dynamicTypeSize.isAccessibilitySize ? nil : 104,
                           height: dynamicTypeSize.isAccessibilitySize ? 160 : 104)
                    .accessibilityLabel("GPS route for \(activity.name)")
            }
        }
        .multilineTextAlignment(.leading)
        .padding(.vertical, 18)
        .contentShape(Rectangle())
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
    @Environment(\.colorScheme) private var colorScheme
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
            .font(.headline.monospacedDigit()).fixedSize(horizontal: false, vertical: true)
            .accessibilityIdentifier("annual-effort")
    }

    private var header: some View {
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
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.bar)
    }

    /// The current year opens on this month; past years open on January.
    private var openingMonth: Int {
        let today = Calendar.current.dateComponents([.year, .month], from: Date())
        return today.year == year ? today.month ?? 1 : 1
    }

    var body: some View {
        ScrollViewReader { proxy in
            calendar
                .safeAreaInset(edge: .top, spacing: 0) { header }
                .onChange(of: model.history?.year, initial: true) { _, loaded in
                    guard loaded == year else { return }
                    // Wait for the months to be laid out before scrolling to one.
                    Task { proxy.scrollTo("month-\(openingMonth)", anchor: .top) }
                }
        }
        .toolbar(.hidden, for: .navigationBar)
    }

    private var calendar: some View {
        ScrollView(.vertical) {
            LazyVStack(alignment: .leading, spacing: 24) {
                if model.isLoadingHistory && model.history?.year != year { ProgressView("Loading year…").frame(maxWidth: .infinity).padding() }
                if !model.historyError.isEmpty { ErrorNotice(message: model.historyError) { await model.loadHistory(year: year) } }
                if let history = model.history, history.year == year {
                    ForEach(YearCalendarMonth.make(year: year, days: history.days)) { month in
                        VStack(alignment: .leading, spacing: 8) {
                            SectionHeading(title: month.title)
                                .accessibilityIdentifier("year-month-\(month.id)")
                            LazyVGrid(columns: columns, spacing: 4) {
                                ForEach(0..<7) { index in
                                    let weekday = (index + 1) % 7
                                    Text(Calendar(identifier: .gregorian).veryShortWeekdaySymbols[weekday])
                                        .font(.caption).foregroundStyle(Color.quiet)
                                        .frame(maxWidth: .infinity).lineLimit(1).minimumScaleFactor(0.5)
                                        .accessibilityLabel(Calendar(identifier: .gregorian).weekdaySymbols[weekday])
                                }
                                ForEach(month.cells) { cell in
                                    if let number = cell.number {
                                        Button { selectedDay = cell.day } label: {
                                            Text(String(number)).font(.callout.monospacedDigit())
                                                .lineLimit(1).minimumScaleFactor(0.6)
                                                .frame(maxWidth: .infinity).frame(height: dayHeight)
                                                .foregroundStyle(dayTextColor(cell.day))
                                                .background(dayColor(cell.day), in: RoundedRectangle(cornerRadius: 8))
                                                .overlay(RoundedRectangle(cornerRadius: 10).stroke(selectedDay?.id == cell.date ? Color.primary : .clear, lineWidth: 1.5).padding(-2))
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
                                if selectedDay.level > 0 {
                                    NavigationLink { DayActivitiesView(day: selectedDay) } label: {
                                        Label("View activities", systemImage: "list.bullet")
                                    }
                                    .buttonStyle(.bordered)
                                    .accessibilityIdentifier("selected-day-activities")
                                }
                            }
                        }
                        .id("month-\(month.id)")
                    }
                } else if !model.isLoadingHistory && model.historyError.isEmpty {
                    ContentUnavailableView("No history loaded", systemImage: "calendar")
                        .containerRelativeFrame(.vertical) { height, _ in height * 0.8 }
                }
            }.padding(.horizontal, 16).padding(.top, 8).padding(.bottom, 88)
        }
        .accessibilityIdentifier("year-calendar")
        .task(id: year) { selectedDay = nil; await model.loadHistory(year: year) }
        .refreshable { await Task { await model.loadHistory(year: year) }.value }
    }

    private func dayColor(_ day: HistoryDay?) -> Color {
        guard let day, day.inRange else { return Color.primary.opacity(0.03) }
        // The server sends levels 0...11; keep every step visibly different.
        return Color.primary.opacity(day.level == 0 ? 0.06 : min(1, 0.10 + 0.90 * Double(day.level) / 11))
    }

    private func dayTextColor(_ day: HistoryDay?) -> Color {
        guard let day, day.inRange else { return .secondary }
        let threshold = colorScheme == .dark ? 5 : 6
        return day.level >= threshold ? Color(uiColor: .systemBackground) : .primary
    }
}

private struct DayActivitiesView: View {
    let day: HistoryDay
    @EnvironmentObject private var model: AppModel
    @State private var activities: [MobileActivity]?
    @State private var failed = false

    private var title: String {
        guard let date = try? Date("\(day.date)T12:00:00Z", strategy: .iso8601) else { return day.date }
        return date.formatted(date: .abbreviated, time: .omitted)
    }

    var body: some View {
        ScrollView {
            LazyVStack(spacing: 0) {
                if failed {
                    ErrorNotice(message: "This day’s activities couldn’t be loaded.") { await load() }
                } else if let activities {
                    if activities.isEmpty {
                        ContentUnavailableView("No activities to show", systemImage: "calendar")
                    }
                    ForEach(activities) { activity in
                        NavigationLink { ActivityDetailView(activityID: activity.id) } label: { ActivityCard(activity: activity) }
                            .buttonStyle(.plain)
                            .accessibilityIdentifier("day-activity-\(activity.id)")
                        Divider()
                    }
                } else {
                    ProgressView("Loading activities…").padding(40)
                }
            }
            .padding(.horizontal, 16)
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .task { if activities == nil { await load() } }
        .refreshable { await load() }
    }

    private func load() async {
        do {
            activities = try await model.fetchDay(day.date)
            failed = false
        } catch {
            guard !Task.isCancelled, !(error is CancellationError) else { return }
            failed = activities == nil
        }
    }
}

private struct FactsView: View {
    @EnvironmentObject private var model: AppModel
    var body: some View {
        List {
            if !model.errorMessage.isEmpty { ErrorNotice(message: model.errorMessage) { await model.refresh() } }
            if model.isLoading && model.activities.isEmpty { ProgressView("Loading facts…") }
            if !model.isLoading && model.errorMessage.isEmpty && model.activities.allSatisfy({ ($0.facts ?? []).isEmpty }) {
                ContentUnavailableView("No collected facts yet", systemImage: "sparkles",
                                       description: Text("Facts will appear here as your activities are analyzed."))
                    .containerRelativeFrame(.vertical) { height, _ in height * 0.8 }
                    .listRowSeparator(.hidden)
            }
            ForEach(model.activities.filter { !($0.facts ?? []).isEmpty }) { activity in
                Section {
                    ForEach(activity.facts ?? []) { fact in
                        NavigationLink { ActivityDetailView(activityID: activity.id, focusedFactID: fact.id) } label: {
                            FactRow(fact: fact)
                        }.accessibilityIdentifier("activity-fact-\(activity.id)-\(fact.id)")
                    }
                } header: {
                    ActivityHeading(activity: activity)
                        .foregroundStyle(.primary)
                        .textCase(nil)
                        .padding(.vertical, 8)
                }
            }
            if model.activities.contains(where: { $0.factsStatus == "error" }) { Text("Some facts could not be loaded. Pull to refresh.").foregroundStyle(.red) }
            if model.activities.contains(where: { $0.factsStatus == "pending" }) { Text("Some activities are still waiting for fact processing. Check Profile for import status.").font(.caption).foregroundStyle(Color.quiet) }
            if model.activities.contains(where: { $0.factsStatus == nil }) { Text("This server does not provide collected facts yet. A backend update is required.").font(.caption).foregroundStyle(Color.quiet) }
            if model.nextCursor != nil { Button { Task { await model.loadMore() } } label: { Text("Load older activities and facts").frame(maxWidth: .infinity, minHeight: 32) }
                .buttonStyle(.bordered).disabled(model.isLoading).listRowSeparator(.hidden) }
        }
        .listStyle(.plain)
        .navigationTitle("Facts")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await Task { await model.refresh() }.value }
    }
}

private struct ProfileView: View {
    @EnvironmentObject private var model: AppModel
    @State private var isConfirmingSignOut = false
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    var body: some View {
        List {
            Section {
                Label(model.athleteName.isEmpty ? "Your Strava account" : model.athleteName, systemImage: "person.crop.circle.fill")
                LabeledContent("Server", value: model.serverURLText)
            } header: {
                SectionHeading(title: "Account")
            }
            Section {
                Button { Task { await model.syncWithStrava() } } label: {
                    HStack {
                        // Large text needs the full width.
                        if !dynamicTypeSize.isAccessibilitySize { Image(systemName: "arrow.triangle.2.circlepath").accessibilityHidden(true) }
                        Text("Sync with Strava").multilineTextAlignment(.center).fixedSize(horizontal: false, vertical: true)
                    }
                    .frame(maxWidth: .infinity, minHeight: 32)
                }
                .buttonStyle(.bordered).buttonBorderShape(.roundedRectangle(radius: 12)).listRowSeparator(.hidden).disabled(model.isSyncing || model.isLoading)
                if model.isSyncing { ProgressView("Requesting Strava sync…") }
                if let sync = model.syncStatus {
                    Text(sync.message)
                    Text("\(sync.completed) imported and analyzed · \(sync.pending) waiting").foregroundStyle(Color.quiet)
                    if sync.failed + sync.blocked > 0 {
                        Text("\(sync.failed) import failures · \(sync.blocked) blocked").font(.subheadline)
                    }
                    if sync.mapFailed + sync.mapBlocked > 0 { Label("\(sync.mapFailed + sync.mapBlocked)", systemImage: "mappin.slash").font(.caption).foregroundStyle(Color.quiet)
                        .accessibilityLabel("\(sync.mapFailed + sync.mapBlocked) activities without optional map details") }
                    if sync.publishingFailed + sync.publishingBlocked > 0 { Text("\(sync.publishingFailed + sync.publishingBlocked) publishing updates need attention").font(.caption) }
                    if let next = sync.nextRunAt { Text("Next attempt: \(Date(timeIntervalSince1970: TimeInterval(next)).formatted())").font(.caption) }
                    ForEach(sync.errors) { error in Text("\(error.message) Reference #\(error.jobID)").font(.caption) }
                    if sync.blocked + sync.publishingBlocked + sync.mapBlocked > 0 { Button("Reconnect Strava") { Task { await model.signIn() } }.buttonStyle(.bordered).disabled(model.isAuthenticating) }
                    if sync.canRetryWork { Button("Retry failed work") { Task { await model.retryActivities() } }.buttonStyle(.bordered) }
                }
            } header: {
                SectionHeading(title: "Activity import")
            }
            if !model.errorMessage.isEmpty {
                Section { ErrorNotice(message: model.errorMessage) { await model.refresh() } }
            }
            Section {
                Button("Sign Out", role: .destructive) { isConfirmingSignOut = true }
                    .confirmationDialog("Sign out of WeirdStats?", isPresented: $isConfirmingSignOut, titleVisibility: .visible) {
                        Button("Sign Out", role: .destructive) { model.signOut() }
                    } message: {
                        Text("You’ll need to connect Strava again to see your activities.")
                    }
            }
        }
        .listStyle(.plain)
        .navigationTitle("Profile")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await Task { await model.refresh() }.value }
    }
}

private struct ErrorNotice: View {
    let message: String
    let retry: () async -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label("Couldn’t refresh", systemImage: "exclamationmark.triangle").font(.headline)
            Text(message).font(.caption).fixedSize(horizontal: false, vertical: true)
            Button("Try again") { Task { await retry() } }.buttonStyle(.bordered)
        }.foregroundStyle(.red).padding(.vertical, 8)
    }
}
