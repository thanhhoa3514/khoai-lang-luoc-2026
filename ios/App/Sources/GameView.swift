import SwiftUI
import PuzzleCore

/// Frames of units ("u3") and tray residents ("r1") in the "game" coordinate space, for the L1 hand and speech bubbles.
private struct FrameKey: PreferenceKey {
    static var defaultValue: [String: CGRect] = [:]
    static func reduce(value: inout [String: CGRect], nextValue: () -> [String: CGRect]) {
        value.merge(nextValue(), uniquingKeysWith: { $1 })
    }
}

private extension View {
    func reportFrame(_ key: String) -> some View {
        background(GeometryReader { g in
            Color.clear.preference(key: FrameKey.self, value: [key: g.frame(in: .named("game"))])
        })
    }
}

struct GameView: View {
    @StateObject private var model: GameModel
    @ObservedObject private var store: LevelStore
    private let index: Int
    private let onNext: (Int) -> Void
    @Environment(\.dismiss) private var dismiss
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var frames: [String: CGRect] = [:]
    @State private var pulseHint = false
    @State private var showWin = false
    @State private var startedAt = Date()
    @State private var showShop = false
    @EnvironmentObject private var backend: Backend
    @EnvironmentObject private var plus: PlusStore
    @Environment(\.scenePhase) private var phase

    /// Set in the Daily: none of the campaign's side effects (progress, gifts, "Next building") apply there.
    struct DailyContext {
        let date: String
        let number: Int?
        let store: DailyStore
    }
    private let daily: DailyContext?
    @State private var dailyResult: DailyStore.Result?
    /// Daily solve time counts only while the app is in front, and survives leaving the screen.
    @State private var activeMs = 0

    init(store: LevelStore, index: Int, onNext: @escaping (Int) -> Void) {
        let level = store.levels[index]
        self.store = store
        self.index = index
        self.onNext = onNext
        daily = nil
        _model = StateObject(wrappedValue: GameModel(level: level, saved: store.savedBoard(level.id), marks: store.savedMarks(level.id),
                                                     onChange: { store.saveBoard(level.id, $0) },
                                                     onMarks: { store.saveMarks(level.id, $0) }))
    }

    init(daily level: Level, date: String, number: Int?, dailyStore: DailyStore, store: LevelStore) {
        self.store = store
        index = -1
        onNext = { _ in }
        daily = DailyContext(date: date, number: number, store: dailyStore)
        _activeMs = State(initialValue: dailyStore.elapsedMs(date))
        _model = StateObject(wrappedValue: GameModel(level: level, saved: dailyStore.savedBoard(date), features: .forDaily(highest: store.highestCompleted),
                                                     onChange: { dailyStore.saveBoard(date, $0) }))
    }

    var body: some View {
        GeometryReader { geo in
            let cell = cellSize(geo.size)
            // Building, hint and tray stay put; only the rules scroll (one-hand play, design/03 §5).
            VStack(spacing: 12) {
                if let c = model.features.caption {
                    Text(c).font(.callout).foregroundStyle(.secondary)
                }
                BuildingView(model: model, cell: cell)
                // The explanation wins space over the rules list, up to 30% of the screen; longer ones scroll
                // inside so the tray stays in view (large text on a small iPhone).
                if let text = model.hint.flatMap({ $0.text.isEmpty ? nil : $0.text }) ?? model.itemNote.map({ [$0] }) {
                    let next: (() -> Void)? = model.hint?.hasNextPage == true ? { model.nextHintPage() } : nil
                    let pages: String? = model.hint.flatMap { $0.pages.count > 1 ? "\($0.page + 1)/\($0.pages.count)" : nil }
                    ViewThatFits(in: .vertical) {
                        HintBanner(text: text, page: pages, onNext: next)
                        ScrollView { HintBanner(text: text, page: pages, onNext: next) }
                    }
                    .frame(maxHeight: geo.size.height * 0.3)
                    .fixedSize(horizontal: false, vertical: true)
                    .layoutPriority(1)
                }
                TrayView(model: model, cell: cell)
                ScrollView {
                    RulesView(model: model).padding(.bottom, 8)
                }
                // The bottom bar floats over content (iOS 26): leave room so the last rule can scroll above it.
                .contentMargins(.bottom, 72, for: .scrollContent)
            }
            .padding(.horizontal)
            .padding(.top, 8)
            .frame(width: geo.size.width, height: geo.size.height, alignment: .top)
        }
        .coordinateSpace(name: "game")
        .onPreferenceChange(FrameKey.self) { frames = $0 }
        .overlay { bubbleOverlay.allowsHitTesting(false) }
        .overlay { handOverlay.allowsHitTesting(false) }
        .overlay { if showWin { solvedBanner } }
        .navigationTitle(daily.map { "Daily \(DailyStore.title($0.date, number: $0.number))" } ?? model.level.id)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItemGroup(placement: .bottomBar) {
                if model.features.undo {
                    Button { model.undo() } label: { Label("Undo", systemImage: "arrow.uturn.backward") }
                        .disabled(model.history.isEmpty)
                }
                if model.features.notes {
                    Spacer()
                    Button { model.notesMode.toggle() } label: {
                        Image(systemName: model.notesMode ? "pencil.circle.fill" : "pencil.circle")
                            .foregroundStyle(model.notesMode ? Color.accentColor : Color.primary)
                    }
                    .accessibilityLabel("Notes")
                    .accessibilityValue(model.notesMode ? "on" : "off")
                    .accessibilityIdentifier("notes")
                }
                Spacer()
                if model.features.check {
                    itemButton(.checkMistakes, title: "Check", ready: model.canCheck) { model.checkMistakes() }
                }
                if model.features.pencil {
                    Spacer()
                    itemButton(.smartPencil, title: "Pencil", ready: model.pencilTarget != nil) { model.usePencil() }
                }
                Spacer()
                if model.features.hintButton {
                    Button {
                        pulseHint = false
                        model.askHint()
                    } label: {
                        Label("Hint", systemImage: pulseHint ? "questionmark.circle.fill" : "questionmark.circle")
                    }
                    .symbolEffect(.pulse, options: .repeating, isActive: pulseHint && !reduceMotion)
                }
            }
        }
        .sensoryFeedback(trigger: model.feedback) { _, new in
            guard let new else { return nil }
            return new.good ? .impact(weight: .light) : .warning
        }
        .sensoryFeedback(.success, trigger: showWin) { _, new in new }
        .onChange(of: model.feedback) { _, new in
            guard let new, !model.isSolved else { return }
            Sound.shared.play(!new.good ? .upset : new.happy ? .happy : .place)
        }
        .onChange(of: showWin) { _, new in if new { Sound.shared.play(.win) } }
        .sheet(isPresented: $showShop) { ShopView() }
        .sheet(item: $dailyResult) { r in DailyResultView(result: r, number: daily?.number) }
        .onAppear {
            model.start()
            if model.isSolved { showWin = true }
            startedAt = Date()
            setUpHintGate()
            let d = model.level.difficulty
            if let daily {
                Analytics.log("daily_start", ["daily_n": daily.number ?? 0, "puzzle_date": daily.date, "is_archive": 0,
                                              "grid": "\(model.puzzle.grid.rows)x\(model.puzzle.grid.cols)"])
            } else {
                Analytics.log("level_start", ["level_ref": model.level.id, "score": d?.score ?? 0, "tmax": d?.tmax ?? "",
                                              "grid": "\(model.puzzle.grid.rows)x\(model.puzzle.grid.cols)"])
            }
        }
        .onDisappear { saveDailyTime() }
        .onChange(of: phase) { old, new in
            // Background time never counts: bank the time only when leaving .active, restart only on return.
            guard daily != nil else { return }
            if old == .active { saveDailyTime() }
            if new == .active { startedAt = Date() }
        }
        .task(id: model.moveCount) { await idleTimer() }
        .task(id: model.bubble?.id) {
            guard let b = model.bubble else { return }
            try? await Task.sleep(for: .seconds(1.5))
            if !Task.isCancelled { model.clearBubble(b.id) }
        }
        .onChange(of: model.isSolved) { _, solved in
            guard solved else { showWin = false; return }
            if let daily {
                finishDaily(daily)
                return
            }
            Analytics.log("level_complete", [
                "level_ref": model.level.id, "solve_ms": Int(Date().timeIntervalSince(startedAt) * 1000),
                "hints_t1": model.hintsByTier[1] ?? 0, "hints_t2": model.hintsByTier[2] ?? 0, "hints_t3": model.hintsByTier[3] ?? 0,
                "undos": model.undos, "items_used": model.itemsUsed, "notes_used": model.notesUsed, "auto_hint_shown": model.autoHintShown ? 1 : 0, "skipped": 0,
            ])
            store.markCompleted(model.level.id)
            model.celebrate()
            Task {
                // Let the windows light up first.
                try? await Task.sleep(for: .seconds(reduceMotion ? 0.2 : 1.2))
                showWin = true
            }
        }
    }

    /// Item buttons show the balance. At 0 they open the shop (the player asked, so this is not a paywall);
    /// otherwise the item is spent only when `act` did something.
    private func itemButton(_ item: Item, title: String, ready: Bool, act: @escaping () -> Bool) -> some View {
        let n = backend.balance(item)
        return Button {
            if n == 0 { showShop = true } else if act() { backend.use(item, level: daily == nil ? model.level.id : nil) }
        } label: {
            // iOS 26 bottom bars draw a Label as its icon only, so the balance is part of the content.
            HStack(spacing: 4) {
                Image(systemName: item.symbol)
                Text("\(n)").font(.subheadline.weight(.semibold)).monospacedDigit()
            }
            .fixedSize()
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("\(item.name), \(n) left")
        }
        .disabled(n > 0 && !ready)
        .accessibilityLabel("\(item.name), \(n) left")
        .accessibilityIdentifier("item.\(item.rawValue)")
    }

    // MARK: Daily (design/06)

    private func saveDailyTime() {
        guard let daily, !model.isSolved else { return }
        activeMs += Int(Date().timeIntervalSince(startedAt) * 1000)
        startedAt = Date()
        daily.store.saveElapsed(daily.date, activeMs)
    }

    /// Locks the puzzle, queues the result for the server (it decides the streak) and shows the result screen.
    private func finishDaily(_ daily: DailyContext) {
        let ms = max(1, activeMs + Int(Date().timeIntervalSince(startedAt) * 1000))
        let hints = model.hintsByTier.values.reduce(0, +)
        let r = DailyStore.Result(date: daily.date, solveMs: ms, hints: hints, mistakes: model.wrongMoves, rows: model.shareRows)
        daily.store.finish(r)
        if let hash = model.solutionHash {
            backend.queueDaily(.init(puzzleDate: daily.date, solveMs: ms, hintsUsed: hints, mistakes: model.wrongMoves,
                                     isArchive: false, tzOffsetMin: TimeZone.current.secondsFromGMT() / 60,
                                     clientCompletedAt: Date(), solutionHash: hash))
        }
        let streak = backend.streak(after: daily.date)
        Analytics.log("daily_complete", [
            "daily_n": daily.number ?? 0, "puzzle_date": daily.date, "solve_ms": ms, "hints": hints, "streak": streak, "is_archive": 0,
            "hints_t1": model.hintsByTier[1] ?? 0, "hints_t2": model.hintsByTier[2] ?? 0, "hints_t3": model.hintsByTier[3] ?? 0,
            "mistakes": model.wrongMoves, "undos": model.undos, "items_used": model.itemsUsed, "notes_used": model.notesUsed,
        ])
        model.celebrate()
        Task {
            try? await Task.sleep(for: .seconds(reduceMotion ? 0.2 : 1.2))
            showWin = true
            dailyResult = r
        }
    }

    // MARK: Hint economy (design/02 §3, §8)

    /// Off (`economy.hints` disabled, Plus) every tier is free. On: tier 1 from today's free ones (L1–10 always free),
    /// tier 3 once as a gift and in the Daily before L26, tier 2 spends a `hint` and opens the shop at 0.
    private func setUpHintGate() {
        let backend = backend, plus = plus, isDaily = daily != nil
        let number = model.features.number, highest = store.highestCompleted
        let levelRef = isDaily ? nil : model.level.id
        let shop = $showShop
        model.allowTier = { tier in
            guard backend.hintEconomy, !plus.isPlus(backend) else { return true }
            switch tier {
            case 1: return (!isDaily && number <= 10) || backend.takeFreeHint()
            case 3: return (isDaily && highest < 26) || backend.takeTier3Intro()
            default: return backend.use(.hint, level: levelRef)
            }
        }
        let m = model
        m.onHintBlocked = { [weak m] tier in
            if tier == 2 { shop.wrappedValue = true } else { m?.itemNote = "No free hints left today. More tomorrow." }
        }
    }

    /// Cells shrink with the screen and the grid (4×5 on a 375pt iPhone SE), never below the 44pt touch target.
    private func cellSize(_ size: CGSize) -> CGFloat {
        let g = model.puzzle.grid
        let byWidth = (size.width - 32 - 16 - 6 * CGFloat(g.cols - 1)) / CGFloat(g.cols)
        let byHeight = (size.height * 0.42 - 16 - 6 * CGFloat(g.rows - 1)) / CGFloat(g.rows)
        return max(44, min(84, byWidth, byHeight))
    }

    private func idleTimer() async {
        pulseHint = false
        switch model.features.autoHint {
        case .none:
            return
        case .pulse(let s):
            try? await Task.sleep(for: .seconds(s))
            if !Task.isCancelled && !model.isSolved { pulseHint = true }
        case .show(let s):
            try? await Task.sleep(for: .seconds(s))
            if !Task.isCancelled { model.showAutoHint() }
        }
    }

    private func frameKey(_ r: Int) -> String { model.unit(of: r).map { "u\($0)" } ?? "r\(r)" }

    @ViewBuilder private var bubbleOverlay: some View {
        if let b = model.bubble, let f = frames[frameKey(b.resident)] {
            Text(b.text)
                .font(.callout.weight(.medium))
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(Capsule().fill(.background).shadow(radius: 3))
                .fixedSize()
                .position(x: min(max(f.midX, 90), max(frames.values.map(\.maxX).max() ?? f.midX, 90) - 10), y: max(f.minY - 18, 14))
                .transition(.opacity)
                .accessibilityHidden(true)
        }
    }

    @ViewBuilder private var handOverlay: some View {
        if let p = model.guide, !model.isSolved, let to = frames["u\(p.unit)"] {
            let from = frames["r\(p.resident)"] ?? to
            let hand = Image(systemName: "hand.point.up.left.fill")
                .font(.system(size: 34))
                .foregroundStyle(.primary.opacity(0.85))
            if reduceMotion {
                hand.position(x: to.midX + 12, y: to.midY + 18)
            } else {
                TimelineView(.animation) { tl in
                    // 4.5 s loop: rest on the resident, glide to the unit, fade.
                    let t = tl.date.timeIntervalSinceReferenceDate.truncatingRemainder(dividingBy: 4.5)
                    let k = min(max((t - 0.5) / 1.5, 0), 1)
                    let e = k * k * (3 - 2 * k)
                    hand
                        .opacity(t < 2.8 ? 1 : 0)
                        .position(x: from.midX + (to.midX - from.midX) * e + 12,
                                  y: from.midY + (to.midY - from.midY) * e + 18)
                }
            }
        }
    }

    @ViewBuilder private var solvedBanner: some View {
        if let daily {
            VStack(spacing: 12) {
                Text("Everyone is happy!").font(.title2.bold())
                Button("See result") { dailyResult = daily.store.results[daily.date] }
                    .buttonStyle(.borderedProminent)
            }
            .padding(24)
            .background(RoundedRectangle(cornerRadius: 16).fill(.regularMaterial))
            .shadow(radius: 8)
        } else {
            levelBanner
        }
    }

    private var levelBanner: some View {
        VStack(spacing: 12) {
            Text("Everyone is happy!").font(.title2.bold())
            if let r = backend.lastReward, r.level == model.level.id {
                Label {
                    Text("Gift: \(r.text)")
                } icon: {
                    Image(systemName: r.item.symbol).foregroundStyle(.orange)
                }
                .font(.headline)
            }
            if let t = BuildingTheme.reward(model.level.id, config: backend.config["levels.rewards"]) {
                Label {
                    Text("Gift: \(t.name) theme")
                } icon: {
                    Image(systemName: "paintpalette.fill").foregroundStyle(.orange)
                }
                .font(.headline)
            }
            Button(index + 1 < store.levels.count ? "Next building" : "Back to the street") {
                if index + 1 < store.levels.count { onNext(index + 1) } else { dismiss() }
            }
            .buttonStyle(.borderedProminent)
        }
        .padding(24)
        .background(RoundedRectangle(cornerRadius: 16).fill(.regularMaterial))
        .shadow(radius: 8)
    }
}

struct HintBanner: View {
    let text: [String]
    /// "1/3" when a tier-3 explanation has more pages.
    var page: String? = nil
    var onNext: (() -> Void)? = nil

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(text, id: \.self) { Text($0).fixedSize(horizontal: false, vertical: true) }
            if page != nil || onNext != nil {
                HStack {
                    if let page { Text(page).font(.caption).foregroundStyle(.secondary).monospacedDigit() }
                    Spacer()
                    if let onNext {
                        Button("Next", action: onNext)
                            .font(.callout.weight(.semibold))
                            .buttonStyle(.bordered)
                            .accessibilityIdentifier("hint.next")
                    }
                }
            }
        }
        .font(.callout)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(12)
        .background(RoundedRectangle(cornerRadius: 12).fill(Color.yellow.opacity(0.2)))
        .accessibilityElement(children: onNext == nil ? .combine : .contain)
    }
}

struct BuildingView: View {
    @ObservedObject var model: GameModel
    let cell: CGFloat
    @Environment(\.buildingTheme) private var theme

    var body: some View {
        let g = model.puzzle.grid
        VStack(spacing: 6) {
            ForEach(Array((1...g.rows).reversed()), id: \.self) { floor in
                HStack(spacing: 6) {
                    ForEach(1...g.cols, id: \.self) { unit in
                        UnitCell(model: model, index: g.index(floor: floor, unit: unit), size: cell)
                    }
                }
            }
        }
        .padding(8)
        .background(RoundedRectangle(cornerRadius: 12).fill(theme.wall))
        .overlay {
            if model.features.special {
                RoundedRectangle(cornerRadius: 12).stroke(Color.yellow, lineWidth: 3)
            }
        }
    }
}

struct UnitCell: View {
    @ObservedObject var model: GameModel
    let index: Int
    let size: CGFloat
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.buildingTheme) private var theme

    var body: some View {
        let r = model.occupant(index)
        let lit = model.hint?.unit == index
        // Units the tier-3 sentence on screen is about.
        let hintMask: UInt64 = model.hint?.lit ?? 0
        let bit: UInt64 = 1 << UInt64(index)
        let explained = !lit && (hintMask & bit) != 0
        let solved = model.isSolved
        ZStack {
            RoundedRectangle(cornerRadius: 8)
                .fill(solved ? theme.light.opacity(0.55) : lit ? Color.yellow.opacity(0.45) : Color(.secondarySystemBackground))
                .overlay {
                    if explained && !solved {
                        RoundedRectangle(cornerRadius: 8).strokeBorder(Color.orange, lineWidth: 2.5)
                    } else if model.notesMode && r == nil && !solved {
                        RoundedRectangle(cornerRadius: 8).strokeBorder(Color.accentColor.opacity(0.5), style: StrokeStyle(lineWidth: 1.5, dash: [4, 3]))
                    }
                }
                // Windows light up one after another when everyone is happy.
                .animation(reduceMotion ? nil : .easeIn(duration: 0.3).delay(solved ? Double(index) * 0.07 : 0), value: solved)
            if let r {
                ResidentBadge(model: model, resident: r, size: size * 0.58)
            } else if let c = model.cross(index) {
                // Pencil crosses are certain (tinted); notes are the player's own guesses (grey).
                Image(systemName: "xmark").font(.system(size: size * 0.4, weight: c == .pencil ? .regular : .light))
                    .foregroundStyle(c == .pencil ? Color.accentColor : Color.secondary)
            } else {
                Text(model.puzzle.grid.label(index)).font(.caption2).lineLimit(1).minimumScaleFactor(0.5)
                    .foregroundStyle(.primary.opacity(0.7))
            }
        }
        .frame(width: size, height: size)
        .reportFrame("u\(index)")
        .contentShape(Rectangle())
        .onTapGesture { model.tapUnit(index) }
        .dropDestination(for: String.self) { items, _ in
            guard let id = items.first, let r = model.puzzle.residentIndex(id) else { return false }
            model.move(r, to: index)
            return true
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Unit \(model.puzzle.grid.label(index)), \(r.map { "\(model.spoken($0)), \(moodWord(model.mood($0)))" } ?? crossWord(model.cross(index)))\(lit ? ", suggested" : explained ? ", in the hint" : "")")
        .accessibilityAddTraits(.isButton)
        .accessibilityAction(named: "Send back to tray") {
            if let r, !model.isGiven(r) { model.remove(r) }
        }
    }
}

private func crossWord(_ c: GameModel.Cross?) -> String {
    switch c {
    case .pencil: return "ruled out"
    case .note: return "crossed out"
    case nil: return "empty"
    }
}

func moodWord(_ m: Mood) -> String {
    switch m {
    case .happy: return "happy"
    case .upset: return "unhappy"
    case .idle: return "settled"
    case .waiting: return "waiting"
    }
}

struct ResidentBadge: View {
    @ObservedObject var model: GameModel
    let resident: Int
    let size: CGFloat

    var body: some View {
        let id = model.id(resident)
        let ring: Color = model.mistakes.contains(resident) ? .red
            : (model.hint?.residents.contains(resident) ?? false) ? .yellow
            : model.selected == resident ? .accentColor : .clear
        VStack(spacing: 2) {
            ZStack {
                Circle().fill(Cast.color(id))
                FaceView(mood: model.mood(resident)).frame(width: size * 0.62, height: size * 0.62)
                if let s = Cast.symbol(id) {
                    Image(systemName: s)
                        .font(.system(size: size * 0.22, weight: .bold))
                        .foregroundStyle(.white)
                        .padding(3)
                        .background(Circle().fill(.black.opacity(0.3)))
                        .offset(x: size * 0.38, y: size * 0.34)
                }
                if model.isGiven(resident) {
                    Image(systemName: "lock.fill")
                        .font(.system(size: max(8, size * 0.18), weight: .bold))
                        .foregroundStyle(.white)
                        .padding(3)
                        .background(Circle().fill(.black.opacity(0.45)))
                        .offset(x: size * 0.36, y: -size * 0.36)
                        .accessibilityHidden(true)
                }
            }
            .frame(width: size, height: size)
            .overlay(Circle().stroke(ring, lineWidth: 3))
            Text(model.name(resident)).font(.caption2).lineLimit(1).minimumScaleFactor(0.7)
            if model.features.attrIcons {
                let icons = model.attrs(resident).compactMap(Cast.attrSymbol)
                if !icons.isEmpty {
                    HStack(spacing: 2) {
                        ForEach(icons, id: \.self) { Image(systemName: $0) }
                    }
                    .font(.system(size: max(9, size * 0.2)))
                    .foregroundStyle(.secondary)
                }
            }
        }
        .draggable(id)
    }
}

struct TrayView: View {
    @ObservedObject var model: GameModel
    let cell: CGFloat

    var body: some View {
        let returning = model.selectedOnBuilding
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(alignment: .top, spacing: 14) {
                ForEach(model.tray, id: \.self) { r in
                    ResidentBadge(model: model, resident: r, size: min(cell, 64) * 0.62)
                        .frame(minWidth: 44, minHeight: 44)
                        .reportFrame("r\(r)")
                        .onTapGesture { model.tapResident(r) }
                        .accessibilityElement(children: .ignore)
                        .accessibilityLabel("\(model.spoken(r)), waiting")
                        .accessibilityAddTraits(.isButton)
                }
                if let r = returning {
                    Text("Tap here to send \(model.name(r)) back")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
            }
            .padding(.horizontal, 8)
            .frame(minHeight: min(cell, 64) + 24)
        }
        .frame(maxWidth: .infinity)
        .background(RoundedRectangle(cornerRadius: 12).fill(returning != nil ? Color.accentColor.opacity(0.08) : .clear))
        .background(RoundedRectangle(cornerRadius: 12).stroke(Color.secondary.opacity(0.3)))
        .contentShape(Rectangle())
        .onTapGesture { model.returnSelected() }
        .dropDestination(for: String.self) { items, _ in
            guard let id = items.first, let r = model.puzzle.residentIndex(id) else { return false }
            model.remove(r)
            return true
        }
    }
}

struct RulesView: View {
    @ObservedObject var model: GameModel

    var body: some View {
        let status = model.ruleStatus
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(model.level.rules.enumerated()), id: \.offset) { i, rule in
                // With someone selected, their rules stay bright and the rest fade.
                let faded = model.selected.map { !model.involves(rule, $0) } ?? false
                HStack(spacing: 8) {
                    Circle().fill(Cast.color(rule.subject)).frame(width: 20, height: 20)
                    (Text(HintText.displayName(rule.subject) + ": ").bold()
                        + Text(HintText.ruleCard(rule, rows: model.puzzle.grid.rows)))
                        .frame(maxWidth: .infinity, alignment: .leading)
                    StatusIcon(status: i < status.count ? status[i] : .open)
                }
                .padding(10)
                .background(RoundedRectangle(cornerRadius: 10)
                    .fill(model.hint?.rule == i ? Color.yellow.opacity(0.35) : Color(.secondarySystemBackground)))
                .opacity(faded ? 0.4 : 1)
                .accessibilityElement(children: .combine)
            }
        }
    }
}

/// Not colour alone: ✓ / ✕ with the colour (design/03 §5).
struct StatusIcon: View {
    let status: RuleStatus

    var body: some View {
        switch status {
        case .happy: Image(systemName: "checkmark.circle.fill").foregroundStyle(.green).accessibilityLabel("happy")
        case .broken: Image(systemName: "xmark.circle.fill").foregroundStyle(.red).accessibilityLabel("unhappy")
        case .open: Image(systemName: "circle").foregroundStyle(.secondary).accessibilityLabel("waiting")
        }
    }
}
