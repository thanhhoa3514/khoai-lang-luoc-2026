// swift-tools-version:5.10
import PackageDescription

let package = Package(
    name: "PuzzleCore",
    platforms: [.iOS(.v17), .macOS(.v14)],
    products: [
        .library(name: "PuzzleCore", targets: ["PuzzleCore"]),
        .executable(name: "pzcli", targets: ["pzcli"]),
    ],
    targets: [
        .target(name: "PuzzleCore"),
        .executableTarget(name: "pzcli", dependencies: ["PuzzleCore"]),
        .testTarget(name: "PuzzleCoreTests", dependencies: ["PuzzleCore"]),
    ]
)
