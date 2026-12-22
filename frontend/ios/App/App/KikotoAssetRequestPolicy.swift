import Foundation

/// Validates asset requests against the configured server, mirroring the
/// Android `KikotoAssetRequestPolicy`. The destination is always the
/// administrator-configured origin; only fixed asset routes may be reached.
struct KikotoAssetRequestPolicy {
    /// The host of `kikoto-asset://asset/<route>` URLs.
    static let assetHost = "asset"

    private static let coverPrefix = "/api/assets/covers/"
    private static let manualPrefix = "/api/assets/manual/"
    private static let mediaPath = try! NSRegularExpression(
        pattern: "^/api/media/[1-9][0-9]*/(?:stream|asset|thumbnail|text|download|subtitles/[0-9]{1,4}\\.vtt)$"
    )
    private static let recordAssetPath = try! NSRegularExpression(
        pattern: "^/api/records/assets/[1-9][0-9]*/(?:stream|thumbnail|subtitle|download|subtitles/[0-9]{1,4}\\.vtt)$"
    )
    private static let recordArtworkPath = try! NSRegularExpression(
        pattern: "^/api/records/folders/[1-9][0-9]*/artwork/(?:poster|backdrop)$"
    )
    // A playlist lists MPEG-TS segments, or fMP4 segments after their initialization section.
    private static let hlsPath = try! NSRegularExpression(
        pattern: "^/api/(?:media|records/assets)/[1-9][0-9]*/hls/(?:index\\.m3u8|init\\.m4s|segment-[0-9]{6}\\.(?:ts|m4s))$"
    )
    private static let hlsSegmentPath = try! NSRegularExpression(
        pattern: "^/api/(?:media|records/assets)/[1-9][0-9]*/hls/(?:init\\.m4s|segment-[0-9]{6}\\.(?:ts|m4s))$"
    )
    private static let remoteWorkPath = try! NSRegularExpression(
        pattern: "^/api/remote-sources/[1-9][0-9]*/works/[^/]+/(?:media|text)$"
    )
    private static let remoteImagePath = try! NSRegularExpression(
        pattern: "^/api/remote-sources/[1-9][0-9]*/images/[^/]+$"
    )

    private let server: URLComponents
    private let scheme: String
    private let host: String
    private let port: Int
    private let basePath: String
    private let bearerCredential: String

    init?(serverURL: String, credential: String) {
        guard
            let components = URLComponents(string: serverURL.trimmingCharacters(in: .whitespaces)),
            let scheme = Self.normalizedScheme(components.scheme),
            let host = components.host, !host.isEmpty,
            components.user == nil, components.password == nil,
            components.query == nil, components.fragment == nil,
            !Self.hasUnsafePath(components.path)
        else { return nil }
        let port = Self.effectivePort(components.port, scheme: scheme)
        guard (1...65535).contains(port) else { return nil }
        let token = credential.trimmingCharacters(in: .whitespaces)
        guard !token.contains("\r"), !token.contains("\n") else { return nil }
        var base = components.percentEncodedPath
        while base.hasSuffix("/") { base.removeLast() }
        var server = components
        server.percentEncodedPath = base
        self.server = server
        self.scheme = scheme
        self.host = host.lowercased()
        self.port = port
        self.basePath = components.path == "/" ? "" : components.path.replacingOccurrences(
            of: "/+$", with: "", options: .regularExpression
        )
        self.bearerCredential = token
    }

    var authorizationHeader: String? {
        bearerCredential.isEmpty ? nil : "Bearer \(bearerCredential)"
    }

    /// Maps `kikoto-asset://asset/<route>?<query>` to the same route on the
    /// configured server, or nil when the route is not an allowed asset.
    func target(forAssetURL url: URL, method: String) -> URL? {
        guard
            let components = URLComponents(url: url, resolvingAgainstBaseURL: false),
            components.host == Self.assetHost,
            components.user == nil, components.password == nil, components.port == nil,
            Self.isReadMethod(method),
            !Self.hasUnsafePath(components.path),
            Self.isAllowedRoute(components.path)
        else { return nil }
        var target = server
        target.percentEncodedPath = server.percentEncodedPath + components.percentEncodedPath
        target.percentEncodedQuery = components.percentEncodedQuery
        target.fragment = nil
        return target.url
    }

    /// Checks a redirect hop on the configured server.
    func allows(_ url: URL, method: String) -> Bool {
        guard
            let components = URLComponents(url: url, resolvingAgainstBaseURL: false),
            let requestScheme = Self.normalizedScheme(components.scheme),
            requestScheme == scheme,
            components.host?.lowercased() == host,
            Self.effectivePort(components.port, scheme: requestScheme) == port,
            components.user == nil, components.password == nil, components.fragment == nil,
            Self.isReadMethod(method),
            !Self.hasUnsafePath(components.path),
            let route = routePath(components.path)
        else { return false }
        return Self.isAllowedRoute(route)
    }

    func isHLSSegment(_ url: URL) -> Bool {
        guard let route = routePath(url.path) else { return false }
        return Self.matches(Self.hlsSegmentPath, route)
    }

    private func routePath(_ rawPath: String) -> String? {
        let path = rawPath.isEmpty ? "/" : rawPath
        if basePath.isEmpty { return path }
        guard path.hasPrefix(basePath + "/") else { return nil }
        return String(path.dropFirst(basePath.count))
    }

    private static func isAllowedRoute(_ route: String) -> Bool {
        if route.hasPrefix(coverPrefix), route.count > coverPrefix.count { return true }
        if route.hasPrefix(manualPrefix), route.count > manualPrefix.count {
            return !route.dropFirst(manualPrefix.count).contains("/")
        }
        return matches(mediaPath, route) ||
            matches(recordAssetPath, route) ||
            matches(recordArtworkPath, route) ||
            matches(hlsPath, route) ||
            matches(remoteWorkPath, route) ||
            matches(remoteImagePath, route)
    }

    private static func matches(_ expression: NSRegularExpression, _ value: String) -> Bool {
        expression.firstMatch(in: value, range: NSRange(value.startIndex..., in: value)) != nil
    }

    private static func isReadMethod(_ method: String) -> Bool {
        let normalized = method.uppercased()
        return normalized == "GET" || normalized == "HEAD"
    }

    private static func normalizedScheme(_ value: String?) -> String? {
        guard let normalized = value?.lowercased(), normalized == "http" || normalized == "https" else { return nil }
        return normalized
    }

    private static func effectivePort(_ port: Int?, scheme: String) -> Int {
        port ?? (scheme == "https" ? 443 : 80)
    }

    private static func hasUnsafePath(_ path: String) -> Bool {
        if path.contains("\\") || path.contains("\0") { return true }
        return path.split(separator: "/", omittingEmptySubsequences: false).contains { $0 == "." || $0 == ".." }
    }
}
