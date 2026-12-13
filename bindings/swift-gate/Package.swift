// swift-tools-version:6.0
import PackageDescription

let package = Package(
    name: "JoltrinSwift",
    platforms: [.macOS(.v15)],
    products: [
        .library(name: "JoltrinSwift", targets: ["JoltrinSwift"]),
        .library(name: "JoltrinIntentsExample", targets: ["JoltrinIntentsExample"]),
    ],
    targets: [
        .target(name: "JoltrinSwift"),
        .target(name: "JoltrinIntentsExample", dependencies: ["JoltrinSwift"]),
        .testTarget(
            name: "JoltrinSwiftTests",
            dependencies: ["JoltrinSwift"],
            resources: [.copy("Fixtures")]
        ),
    ]
)
