import SwiftUI
import PuzzleCore

/// Home card for the Daily (design/06, design/01 §6: opens after L12).
struct DailyCard: View {
    @EnvironmentObject private var daily: DailyStore
    @EnvironmentObject private var backend: Backend
    let open: () -> Void

    var body: some View {
        let done = daily.todayResult
        let number = DailyStore.number(daily.today, config: backend.config)
        Button(action: open) {
            HStack(spacing: 12) {
                Image(systemName: done == nil ? "calendar" : "checkmark").font(.title2).foregroundStyle(.white)
                    .frame(width: 44, height: 44).background(Circle().fill(done == nil ? Color.orange : Color.green))
                VStack(alignment: .leading, spacing: 2) {
                    Text("Daily \(DailyStore.title(daily.today, number: number))").font(.headline)
                    Text(done.map { "Solved in \(DailyStore.clock($0.solveMs))" } ?? "Today's building").font(.subheadline)
                        .foregroundStyle(.secondary)
                }
                Spacer()
                if backend.currentStreak > 0 {
                    Text("🔥 \(backend.currentStreak)").font(.headline).monospacedDigit()
                }
                Image(systemName: done == nil ? "play.fill" : "chevron.right").foregroundStyle(Color.orange)
            }
            .padding(12)
            .background(RoundedRectangle(cornerRadius: 14).fill(Color.orange.opacity(0.12)))
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Daily, \(done.map { "solved in \(DailyStore.clock($0.solveMs))" } ?? "not played yet")\(backend.currentStreak > 0 ? ", streak \(backend.currentStreak)" : "")")
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("daily")
    }
}

/// Loads today's puzzle; a solved Daily only shows its result (it is locked until tomorrow).
struct DailyScreen: View {
    @EnvironmentObject private var daily: DailyStore
    @EnvironmentObject private var backend: Backend
    @EnvironmentObject private var store: LevelStore
    /// Solving here keeps the game on screen for the celebration and result sheet; only a Daily solved before
    /// opening shows its result in place of the puzzle.
    @State private var playing = false

    var body: some View {
        let date = daily.today
        let number = DailyStore.number(date, config: backend.config)
        Group {
            if let r = daily.results[date], !playing {
                DailyResultView(result: r, number: number, inSheet: false)
                    .navigationTitle("Daily \(DailyStore.title(date, number: number))")
            } else {
                switch daily.state {
                case .ready(let level) where level.id == "daily-\(date)":
                    GameView(daily: level, date: date, number: number, dailyStore: daily, store: store)
                        .id(date)
                        .onAppear { playing = true }
                case .unavailable:
                    ContentUnavailableView("No Daily today", systemImage: "calendar",
                                           description: Text("Come back tomorrow for a new building."))
                case .failed:
                    ContentUnavailableView {
                        Label("Couldn't load the Daily", systemImage: "wifi.slash")
                    } description: {
                        Text("Check your connection and try again.")
                    } actions: {
                        Button("Try again") { Task { await daily.load(backend) } }.buttonStyle(.borderedProminent)
                    }
                default:
                    ProgressView()
                }
            }
        }
        .navigationBarTitleDisplayMode(.inline)
        .task(id: date) { await daily.load(backend) }
    }
}

/// Result (design/06 §3): time, hints, streak, "faster than X%" when there are enough solves, Share, next puzzle.
struct DailyResultView: View {
    let result: DailyStore.Result
    let number: Int?
    var inSheet = true
    @EnvironmentObject private var backend: Backend
    @Environment(\.dismiss) private var dismiss
    @State private var stats: Wire.DailyStats?
    @State private var askPush = false

    private var streak: Int { backend.streak(after: result.date) }

    var body: some View {
        if inSheet {
            NavigationStack {
                content
                    .navigationTitle("Daily \(DailyStore.title(result.date, number: number))")
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar { Button("Done") { dismiss() } }
            }
        } else {
            content
        }
    }

    private var content: some View {
        ScrollView {
            VStack(spacing: 20) {
                Text("Everyone is happy!").font(.title2.bold())
                HStack(spacing: 12) {
                    stat("Time", DailyStore.clock(result.solveMs), "stopwatch")
                    stat("Hints", "\(result.hints)", "lightbulb")
                    stat("Streak", "\(streak)", "flame.fill")
                }
                if streak == 1 && backend.maxStreak > 1 {
                    Text("New streak starts today. Your best is still \(backend.maxStreak).")
                        .font(.callout).foregroundStyle(.secondary).multilineTextAlignment(.center)
                }
                if let s = stats, s.available, let p = s.fasterThanPct {
                    Text("Faster than \(Int(p.rounded()))% of players today").font(.headline)
                }
                Text(result.rows.joined(separator: "\n"))
                    .font(.title)
                    .multilineTextAlignment(.center)
                    .accessibilityLabel("Your board as colored squares")
                ShareLink(item: DailyStore.shareText(result, number: number, streak: streak)) {
                    Label("Share", systemImage: "square.and.arrow.up").font(.headline).frame(maxWidth: .infinity)
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.large)
                .simultaneousGesture(TapGesture().onEnded {
                    Analytics.log("daily_share", ["daily_n": number ?? 0, "puzzle_date": result.date])
                })
                .accessibilityIdentifier("daily.share")
                if askPush { pushCard }
                HStack(spacing: 4) {
                    Text("Next building in")
                    Text(Self.tomorrow(), style: .timer).monospacedDigit()
                }
                .font(.subheadline)
                .foregroundStyle(.secondary)
            }
            .padding()
        }
        .task {
            await Push.shared.refreshStatus()
            askPush = Self.shouldAskPush()
            stats = await backend.dailyStats(result.date)
        }
    }

    private func stat(_ title: String, _ value: String, _ symbol: String) -> some View {
        VStack(spacing: 4) {
            Image(systemName: symbol).foregroundStyle(.orange)
            Text(value).font(.title3.bold()).monospacedDigit().lineLimit(1).minimumScaleFactor(0.6)
            Text(title).font(.caption).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 10)
        .background(RoundedRectangle(cornerRadius: 12).fill(Color(.secondarySystemBackground)))
        .accessibilityElement(children: .combine)
    }

    /// Our own ask before iOS's (design/03 §2): right after a Daily; "Not now" waits 7 days.
    private var pushCard: some View {
        VStack(spacing: 10) {
            Text("Get a reminder when tomorrow's building is ready?").font(.headline).multilineTextAlignment(.center)
            HStack {
                Button("Not now") {
                    UserDefaults.standard.set(Date(), forKey: "push.softAskedAt")
                    Analytics.log("push_soft_prompt", ["result": "later"])
                    askPush = false
                }
                .buttonStyle(.bordered)
                Button("Remind me") {
                    Analytics.log("push_soft_prompt", ["result": "yes"])
                    askPush = false
                    Task { await Push.shared.request() }
                }
                .buttonStyle(.borderedProminent)
            }
        }
        .padding()
        .frame(maxWidth: .infinity)
        .background(RoundedRectangle(cornerRadius: 14).fill(Color.accentColor.opacity(0.12)))
    }

    private static func shouldAskPush() -> Bool {
        guard Push.shared.status == .notDetermined else { return false }
        guard let last = UserDefaults.standard.object(forKey: "push.softAskedAt") as? Date else { return true }
        return Date().timeIntervalSince(last) > 7 * 86_400
    }

    private static func tomorrow() -> Date {
        let c = Calendar.current
        return c.date(byAdding: .day, value: 1, to: c.startOfDay(for: Date())) ?? Date().addingTimeInterval(86_400)
    }
}
