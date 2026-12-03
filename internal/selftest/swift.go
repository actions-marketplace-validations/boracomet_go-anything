package selftest

import "github.com/boracomet/go-anything/internal/core"

func init() {
	registerOriginal(spec{
		lang: core.LangSwift, dir: "swift", unit: "Sources/SelftestUnit/Unit.swift", source: swiftOriginal,
		scoreGo: "int64", scoreTS: "int", errPrefix: "UnitError: ", wrongPrefix: "OtherError: ", wholeFloats: true,
		project: "Package.swift", projectText: swiftPackage,
		runtime: "swiftc", classInErrorType: true,
		toolchainMissing: func() string {
			if !onPath("swiftc") {
				return "swiftc missing (Swift)"
			}
			return ""
		},
	})
}

const swiftPackage = `// swift-tools-version:5.9
import PackageDescription

let package = Package(
    name: "SelftestUnit",
    targets: [.target(name: "SelftestUnit")]
)
`

const swiftOriginal = `public struct UnitError: Error, CustomStringConvertible {
    public let description: String
    public init(_ description: String) { self.description = description }
}

public func shout(_ text: String) throws -> String {
    if text.isEmpty {
        throw UnitError("text must not be empty")
    }
    return text + "!"
}

public func grade(_ score: Int) throws -> String {
    if score < 0 {
        throw UnitError("score must not be negative")
    }
    if score >= 90 {
        return "excellent result"
    }
    if score >= 60 {
        return "passing result"
    }
    return "failing result"
}

public func half(_ x: Double) -> Double {
    return x / 2
}
`
