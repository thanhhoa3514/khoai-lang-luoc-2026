public extension Difficulty {
    /// score = 10 × (Tmax − 1) + Σ step cost + 0.5 × units (design/01 §3.1).
    init(steps: [Step], grid: Grid) {
        let tmax = steps.map(\.technique).max() ?? .t1
        let cost = steps.reduce(0.0) { $0 + $1.technique.cost }
        var by: [String: Int] = ["T1": 0, "T2": 0, "T3": 0, "T4": 0]
        for s in steps { by[s.technique.name, default: 0] += 1 }
        self.init(score: Double(10 * (tmax.rawValue - 1)) + cost + 0.5 * Double(grid.count),
                  tmax: tmax.name, steps: steps.count, byTechnique: by)
    }
}
