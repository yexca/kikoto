import Foundation

// Checks the shell's route policies against contract/native-routes.json. The
// policies need only Foundation, so `make ios-test` builds them for macOS and
// needs no simulator.

struct Contract: Decodable {
    struct Samples: Decodable {
        let allowed: [String]
        let refused: [String]
    }

    struct Downloads: Decodable {
        let file: [String]
        let lyrics: [String]
        let cover: [String]
        let refused: [String]
    }

    let assets: Samples
    let downloads: Downloads
}

var failures = 0
func check(_ condition: Bool, _ message: String) {
    guard !condition else { return }
    failures += 1
    print("FAIL: \(message)")
}

guard CommandLine.arguments.count == 2 else { fatalError("usage: contract-tests <native-routes.json>") }
let contract = try JSONDecoder().decode(
    Contract.self,
    from: Data(contentsOf: URL(fileURLWithPath: CommandLine.arguments[1]))
)

let server = "https://server.example.invalid:8443/kikoto"
let policy = KikotoAssetRequestPolicy(serverURL: server, credential: "synthetic-token")!
func target(_ route: String, _ method: String = "GET") -> URL? {
    policy.target(forAssetURL: URL(string: "kikoto-asset://asset\(route)")!, method: method)
}

check(!contract.assets.allowed.isEmpty, "the contract lists no asset routes")
for route in contract.assets.allowed {
    check(target(route)?.absoluteString == server + route, "asset \(route) does not reach the server")
    check(policy.allows(URL(string: server + route)!, method: "HEAD"), "redirect to \(route) is refused")
    check(target(route, "POST") == nil, "POST \(route) is accepted")
}
for route in contract.assets.refused {
    check(target(route) == nil, "asset \(route) is accepted")
    check(!policy.allows(URL(string: server + route)!, method: "GET"), "redirect to \(route) is accepted")
}

// The session credential stays on the configured origin and base path.
for url in [
    "http://server.example.invalid:8443/kikoto/api/media/7/stream",
    "https://server.example.invalid/kikoto/api/media/7/stream",
    "https://other.example.invalid:8443/kikoto/api/media/7/stream",
    "https://server.example.invalid:8443/kikoto-other/api/media/7/stream",
    "https://server.example.invalid:8443/kikoto/api/assets/covers/%2e%2e/example.png",
] {
    check(!policy.allows(URL(string: url)!, method: "GET"), "redirect to \(url) is accepted")
}

let downloads = contract.downloads
for source in downloads.file { check(OfflinePaths.isDownloadSource(source), "download \(source) is refused") }
for source in downloads.lyrics { check(OfflinePaths.isLyricsSource(source), "lyrics \(source) are refused") }
for source in downloads.cover { check(OfflinePaths.isCoverSource(source), "cover \(source) is refused") }
for source in downloads.refused {
    check(
        !OfflinePaths.isDownloadSource(source) && !OfflinePaths.isLyricsSource(source) && !OfflinePaths.isCoverSource(source),
        "download source \(source) is accepted"
    )
}

if failures > 0 { exit(1) }
print("The iOS route policies match the contract.")
