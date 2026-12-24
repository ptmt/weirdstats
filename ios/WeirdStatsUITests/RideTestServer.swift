import Foundation
import Network

// Explicit synthetic HTTP fixture. Never included in the application target.
final class RideTestServer {
    private let listener: NWListener
    private let state = State()
    let url: String

    private final class State {
        let lock = NSLock()
        var delay: TimeInterval = 0
        var feedIDs = [42, 43]
        var heldReplies: [() -> Void]?
        var requests: [String] = []
        var connections: [NWConnection] = []
    }
    var requests: [String] {
        state.lock.lock(); defer { state.lock.unlock() }
        return state.requests
    }
    func delayResponses(_ seconds: TimeInterval) {
        state.lock.lock(); defer { state.lock.unlock() }
        state.delay = seconds
    }
    func holdResponses(withFeedIDs ids: [Int]) {
        state.lock.lock(); defer { state.lock.unlock() }
        state.feedIDs = ids
        state.heldReplies = []
    }
    func releaseResponses() {
        state.lock.lock()
        let replies = state.heldReplies ?? []
        state.heldReplies = nil
        state.lock.unlock()
        replies.forEach { $0() }
    }
    init() throws {
        listener = try NWListener(using: .tcp, on: .any)
        let ready = DispatchSemaphore(value: 0)
        listener.stateUpdateHandler = { state in if case .ready = state { ready.signal() } }
        listener.newConnectionHandler = { [state] connection in
            state.lock.lock()
            state.connections.append(connection)
            state.lock.unlock()
            connection.start(queue: .global())
            connection.receive(minimumIncompleteLength: 1, maximumLength: 8192) { data, _, _, _ in
                let path = String(data: data ?? Data(), encoding: .utf8)?.components(separatedBy: " ").dropFirst().first ?? ""
                state.lock.lock()
                let feedIDs = state.feedIDs
                state.lock.unlock()
                let body = Self.body(path: path, feedIDs: feedIDs)
                let response = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nCache-Control: no-store\r\nContent-Length: \(body.utf8.count)\r\nConnection: close\r\n\r\n\(body)"
                let reply = { connection.send(content: Data(response.utf8), completion: .contentProcessed { _ in connection.cancel() }) }
                state.lock.lock()
                state.requests.append(String(data: data ?? Data(), encoding: .utf8)?.components(separatedBy: "\r\n").first ?? "")
                let delay = state.delay
                if state.heldReplies != nil {
                    state.heldReplies?.append(reply)
                    state.lock.unlock()
                    return
                }
                state.lock.unlock()
                DispatchQueue.global().asyncAfter(deadline: .now() + delay, execute: reply)
            }
        }
        listener.start(queue: .global())
        guard ready.wait(timeout: .now() + 5) == .success, let port = listener.port else { throw NSError(domain: "RideTestServer", code: 1) }
        url = "http://127.0.0.1:\(port.rawValue)"
    }
    deinit {
        listener.cancel()
        state.lock.lock()
        let connections = state.connections
        state.connections = []
        state.lock.unlock()
        connections.forEach { $0.cancel() }
    }
    static func activity(_ id: Int) -> [String: Any] {
        let route = id == 42 ? [
            ["lat": 52.500, "lon": 13.400], ["lat": 52.504, "lon": 13.398],
            ["lat": 52.508, "lon": 13.402], ["lat": 52.507, "lon": 13.404],
            ["lat": 52.510, "lon": 13.410], ["lat": 52.506, "lon": 13.414],
            ["lat": 52.503, "lon": 13.410], ["lat": 52.502, "lon": 13.405],
            ["lat": 52.500, "lon": 13.400]
        ] : []
        return ["id": id, "name": "Test ride \(id)", "type": "Ride", "type_label": "Ride", "start_time": id == 43 ? "2025-01-02T12:00:00Z" : ISO8601DateFormatter().string(from: Date()), "distance": "48.2 km", "duration": "1h 42m", "speed": "28.4 km/h", "power": "212 W", "climb": "540 m", "stop_count": 0, "light_stops": 0, "road_crossings": 0, "detected_fact_count": 1, "route": route, "route_status": id == 42 ? "available" : "no_gps", "processing_status": id == 43 ? "maps_error" : "", "facts_status": "available", "facts": [["id": "segment", "kind": "segment", "title": "Stored test segment", "summary": "Synthetic test evidence only", "path": Array(route.prefix(4))]]]
    }
    static func body(path: String, feedIDs: [Int] = [42, 43]) -> String {
        let object: [String: Any]
        if path == "/api/mobile/me" {
            object = ["user_id": 1, "connected": true, "athlete": ["id": 1, "name": "UI test account"], "activities_url": "/api/mobile/activities"]
        } else if path == "/api/mobile/activities/42" || path == "/api/mobile/activities/43" {
            // Ride 42 has enough stops to make its page scroll.
            let stops: [[String: Any]] = path.hasSuffix("42") ? (0..<6).map {
                ["lat": 52.500 + Double($0) * 0.001, "lon": 13.400, "start_seconds": $0 * 40, "duration": "12s", "duration_seconds": 12, "has_traffic_light": true, "has_road_crossing": false]
            } : []
            var ride = activity(path.hasSuffix("42") ? 42 : 43)
            ride["stop_count"] = stops.count
            object = ["activity": ride, "stops": stops, "stats_status": "available", "stop_total": "\(stops.count * 12)s"]
        } else if path.contains("year=") {
            let components = URLComponents(string: "http://fixture\(path)")
            let year = Int(components?.queryItems?.first(where: { $0.name == "year" })?.value ?? "") ?? 2024
            var calendar = Calendar(identifier: .gregorian)
            calendar.timeZone = TimeZone(secondsFromGMT: 0)!
            let start = calendar.date(from: DateComponents(year: year, month: 1, day: 1))!
            let count = calendar.range(of: .day, in: .year, for: start)!.count
            let days: [[String: Any]] = (0..<count).map { offset in
                let date = calendar.date(byAdding: .day, value: offset, to: start)!
                let c = calendar.dateComponents([.month, .day], from: date)
                let key = String(format: "%04d-%02d-%02d", year, c.month!, c.day!)
                let tooltip = c.month == 1 && c.day == 1 ? "Jan 1 · 2.5 effort hours · fixture" :
                    (c.month == 2 && c.day == 29 ? "Feb 29 · 1.5 effort hours · fixture" : "\(key) · synthetic fixture")
                return ["Date": key, "Tooltip": tooltip, "Level": offset % 9, "InRange": true]
            }
            object = ["activities": [], "years": [2025, 2024],
                      "history": ["Year": year, "TotalEffort": year == 2024 ? 4.0 : 3.0, "Days": days]]
        } else { object = ["activities": feedIDs.map(activity)] }
        return String(data: try! JSONSerialization.data(withJSONObject: object), encoding: .utf8)!
    }
}
