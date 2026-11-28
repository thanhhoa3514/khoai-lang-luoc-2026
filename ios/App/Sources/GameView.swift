import SwiftUI
import PuzzleCore

struct GameView: View {
    @StateObject private var model: GameModel
    @ObservedObject private var store: LevelStore
    private let index: Int
    private let onNext: (Int) -> Void
    @Environment(\.dismiss) private var dismiss

    init(store: LevelStore, index: Int, onNext: @escaping (Int) -> Void) {
        let level = store.levels[index]
        self.store = store
        self.index = index
        self.onNext = onNext
        _model = StateObject(wrappedValue: GameModel(level: level, saved: store.savedBoard(level.id)) { board in
            store.saveBoard(level.id, board)
        })
    }

    var body: some View {
        ScrollView {
            VStack(spacing: 16) {
                BuildingView(model: model)
                TrayView(model: model)
                RulesView(model: model)
                if let h = model.hint, !h.text.isEmpty {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(h.text, id: \.self) { Text($0) }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(12)
                    .background(RoundedRectangle(cornerRadius: 12).fill(Color.yellow.opacity(0.2)))
                }
            }
            .padding()
        }
        .navigationTitle(model.level.id)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItemGroup(placement: .bottomBar) {
                Button { model.undo() } label: { Label("Undo", systemImage: "arrow.uturn.backward") }
                    .disabled(model.history.isEmpty)
                Spacer()
                Button { model.checkMistakes() } label: { Label("Check", systemImage: "checkmark.circle") }
                Spacer()
                Button { model.askHint() } label: { Label("Hint", systemImage: "questionmark.circle") }
            }
        }
        .overlay {
            if model.isSolved { solvedBanner }
        }
        .onChange(of: model.isSolved) { _, solved in
            if solved { store.markCompleted(model.level.id) }
        }
    }

    private var solvedBanner: some View {
        VStack(spacing: 12) {
            Text("Everyone is happy!").font(.title2.bold())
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

enum Palette {
    static let colors: [Color] = [.orange, .teal, .purple, .pink, .indigo, .green, .brown, .blue, .red, .mint, .cyan, .yellow]
    static func color(for id: String) -> Color {
        colors[id.unicodeScalars.reduce(0) { ($0 &* 31 &+ Int($1.value)) & 0xFFFF } % colors.count]
    }
}

struct BuildingView: View {
    @ObservedObject var model: GameModel

    var body: some View {
        let g = model.puzzle.grid
        VStack(spacing: 6) {
            ForEach(Array((1...g.rows).reversed()), id: \.self) { floor in
                HStack(spacing: 6) {
                    ForEach(1...g.cols, id: \.self) { unit in
                        UnitCell(model: model, index: g.index(floor: floor, unit: unit))
                    }
                }
            }
        }
        .padding(8)
        .background(RoundedRectangle(cornerRadius: 12).fill(Color.brown.opacity(0.15)))
    }
}

struct UnitCell: View {
    @ObservedObject var model: GameModel
    let index: Int

    var body: some View {
        let r = model.occupant(index)
        let lit = model.hint?.unit == index
        ZStack {
            RoundedRectangle(cornerRadius: 8)
                .fill(lit ? Color.yellow.opacity(0.5) : Color(.secondarySystemBackground))
            if let r {
                ResidentBadge(model: model, resident: r)
            } else {
                Text(model.puzzle.grid.label(index)).font(.caption2).foregroundStyle(.secondary)
            }
        }
        .frame(width: 68, height: 68)
        .contentShape(Rectangle())
        .onTapGesture { model.tapUnit(index) }
        .dropDestination(for: String.self) { items, _ in
            guard let id = items.first, let r = model.puzzle.residentIndex(id) else { return false }
            model.move(r, to: index)
            return true
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Unit \(model.puzzle.grid.label(index)), \(r.map { model.name($0) } ?? "empty")")
        .accessibilityAddTraits(.isButton)
    }
}

struct ResidentBadge: View {
    @ObservedObject var model: GameModel
    let resident: Int

    var body: some View {
        let id = model.puzzle.residentIDs[resident]
        let ring: Color = model.mistakes.contains(resident) ? .red
            : (model.hint?.residents.contains(resident) ?? false) ? .yellow
            : model.selected == resident ? .accentColor : .clear
        VStack(spacing: 2) {
            ZStack {
                Circle().fill(Palette.color(for: id))
                Text(String(model.name(resident).prefix(1))).font(.headline).foregroundStyle(.white)
                if model.isGiven(resident) {
                    Image(systemName: "lock.fill").font(.system(size: 9)).foregroundStyle(.white).offset(x: 14, y: -14)
                }
            }
            .frame(width: 40, height: 40)
            .overlay(Circle().stroke(ring, lineWidth: 3))
            Text(model.name(resident)).font(.caption2).lineLimit(1)
        }
        .draggable(id)
    }
}

struct TrayView: View {
    @ObservedObject var model: GameModel

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 14) {
                ForEach(model.tray, id: \.self) { r in
                    ResidentBadge(model: model, resident: r)
                        .frame(minWidth: 44, minHeight: 44)
                        .onTapGesture { model.tapResident(r) }
                        .accessibilityAddTraits(.isButton)
                }
            }
            .padding(.horizontal, 4)
            .frame(minHeight: 64)
        }
        .background(RoundedRectangle(cornerRadius: 12).stroke(Color.secondary.opacity(0.3)))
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
                HStack(spacing: 8) {
                    Circle().fill(Palette.color(for: rule.subject)).frame(width: 20, height: 20)
                    (Text(HintText.displayName(rule.subject) + ": ").bold()
                        + Text(HintText.ruleCard(rule, rows: model.puzzle.grid.rows)))
                        .frame(maxWidth: .infinity, alignment: .leading)
                    StatusIcon(status: i < status.count ? status[i] : .open)
                }
                .padding(10)
                .background(RoundedRectangle(cornerRadius: 10)
                    .fill(model.hint?.rule == i ? Color.yellow.opacity(0.35) : Color(.secondarySystemBackground)))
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
