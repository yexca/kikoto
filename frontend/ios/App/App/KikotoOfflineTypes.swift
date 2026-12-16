import CryptoKit
import Foundation

/// A refused offline store call; `code` matches the plugin contract's `OfflineErrorCode`.
struct OfflineError: Error {
    static let insufficientSpace = "insufficient-space"
    static let locationUnavailable = "location-unavailable"
    static let locationRequired = "location-required"
    static let busy = "busy"
    static let targetExists = "target-exists"
    static let needsLogin = "needs-login"
    static let invalidRequest = "invalid-request"
    static let http = "http"
    static let sizeMismatch = "size-mismatch"
    static let io = "io"

    let code: String
    let message: String

    init(_ code: String, _ message: String) {
        self.code = code
        self.message = message
    }
}

/// JSON value helpers that preserve exact numeric and string types without NSNumber/Bool confusion.
enum OfflineJson {
    static func string(_ dict: [String: Any]?, _ key: String) -> String? {
        guard let value = dict?[key] as? String else { return nil }
        return value
    }

    static func string(_ dict: [String: Any]?, _ key: String, default fallback: String) -> String {
        string(dict, key) ?? fallback
    }

    static func bool(_ dict: [String: Any]?, _ key: String) -> Bool? {
        guard let raw = dict?[key] else { return nil }
        if let value = raw as? Bool {
            // In ObjC bridging, NSNumber wraps both Bool and Int; verify CFBoolean type.
            if let number = raw as? NSNumber {
                return CFGetTypeID(number) == CFBooleanGetTypeID() ? value : nil
            }
            return value
        }
        return nil
    }

    static func bool(_ dict: [String: Any]?, _ key: String, default fallback: Bool) -> Bool {
        bool(dict, key) ?? fallback
    }

    static func int64(_ dict: [String: Any]?, _ key: String) -> Int64? {
        guard let raw = dict?[key], !(raw is NSNull) else { return nil }
        if let number = raw as? NSNumber {
            if CFGetTypeID(number) == CFBooleanGetTypeID() { return nil }
            let doubleVal = number.doubleValue
            guard doubleVal.isFinite, floor(doubleVal) == doubleVal else { return nil }
            return number.int64Value
        }
        return nil
    }

    static func double(_ dict: [String: Any]?, _ key: String) -> Double? {
        guard let raw = dict?[key], !(raw is NSNull) else { return nil }
        if let number = raw as? NSNumber {
            if CFGetTypeID(number) == CFBooleanGetTypeID() { return nil }
            let val = number.doubleValue
            return val.isFinite ? val : nil
        }
        return nil
    }

    static func object(_ dict: [String: Any]?, _ key: String) -> [String: Any]? {
        dict?[key] as? [String: Any]
    }

    static func array(_ dict: [String: Any]?, _ key: String) -> [Any]? {
        dict?[key] as? [Any]
    }

    static func strings(_ dict: [String: Any]?, _ key: String) -> [String]? {
        guard let raw = dict?[key] as? [Any] else { return nil }
        var result: [String] = []
        result.reserveCapacity(raw.count)
        for item in raw {
            guard let text = item as? String else { return nil }
            result.append(text)
        }
        return result
    }

    static func parseObject(_ data: Data) -> [String: Any]? {
        guard let parsed = try? JSONSerialization.jsonObject(with: data, options: []),
              let dict = parsed as? [String: Any]
        else { return nil }
        return dict
    }

    static func serialize(_ object: Any) throws -> Data {
        try JSONSerialization.data(withJSONObject: object, options: [])
    }

    static func deepCopy(_ value: Any) -> Any {
        if value is NSNull { return NSNull() }
        if let dict = value as? [String: Any] {
            var copy: [String: Any] = [:]
            copy.reserveCapacity(dict.count)
            for (k, v) in dict { copy[k] = deepCopy(v) }
            return copy
        }
        if let arr = value as? [Any] {
            return arr.map { deepCopy($0) }
        }
        return value
    }

    static func isoTimestamp(_ date: Date = Date()) -> String {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return formatter.string(from: date)
    }
}

/// Names, paths, and server routes of offline downloads, mirroring Android's `OfflinePaths`.
enum OfflinePaths {
    static let manifest = "manifest.json"
    static let partSuffix = ".part"
    static let privateDir = ".kikoto"
    static let tmpSuffix = ".tmp"

    /// A file name leaves room for the ".part" suffix within 255 UTF-8 bytes.
    static let maxNameBytes = 255 - partSuffix.utf8.count
    private static let hashChars = 8
    private static let maxKeptExtensionBytes = 16

    private static let workCodeRegex = try! NSRegularExpression(pattern: "^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$")
    private static let downloadSourceRegex = try! NSRegularExpression(pattern: "^/api/media/[1-9][0-9]{0,18}/download$")
    private static let lyricsSourceRegex = try! NSRegularExpression(pattern: "^/api/media/[1-9][0-9]{0,18}/text\\?format=lyrics$")
    private static let coverSourceRegex = try! NSRegularExpression(pattern: "^/api/assets/covers/[^?#\\\\]+(?:\\?[^#\\\\]*)?$")
    private static let strongETagRegex = try! NSRegularExpression(pattern: "^\"[\\x21\\x23-\\x7E]{1,128}\"$")
    private static let reservedRootNameRegex = try! NSRegularExpression(
        pattern: "^(?:manifest\\.json(?:\\.tmp)?|cover\\..*|\\.kikoto)$",
        options: .caseInsensitive
    )

    /// Whether a name directly in a work folder is one the app keeps for itself: the manifest, the cover, or `.kikoto/`.
    static func isReservedRootName(_ name: String) -> Bool {
        matches(reservedRootNameRegex, name)
    }

    static func isWorkCode(_ value: String?) -> Bool {
        guard let value else { return false }
        return matches(workCodeRegex, value)
    }

    /// A tree path is a non-empty list of non-empty segments with no "." or "..".
    static func isTreePath(_ value: String?) -> Bool {
        guard let value, !value.isEmpty, value.count <= 4096, !value.contains("\0") else { return false }
        for segment in value.split(separator: "/", omittingEmptySubsequences: false) {
            if segment.isEmpty || segment == "." || segment == ".." { return false }
        }
        return true
    }

    /// A stored path stays inside its location: relative, with no empty, "." or ".." segment.
    static func isSafeRelativePath(_ value: String?) -> Bool {
        guard let value, !value.isEmpty, !value.contains("\\"), !value.contains("\0") else { return false }
        for segment in value.split(separator: "/", omittingEmptySubsequences: false) {
            if segment.isEmpty || segment == "." || segment == ".." { return false }
        }
        return true
    }

    static func isDownloadSource(_ value: String?) -> Bool {
        guard let value else { return false }
        return matches(downloadSourceRegex, value)
    }

    static func isLyricsSource(_ value: String?) -> Bool {
        guard let value else { return false }
        return matches(lyricsSourceRegex, value)
    }

    /// A strong entity tag as the server sent it, or nil for a missing, weak,
    /// or malformed one. Only a strong tag may validate an If-Range resume.
    static func strongETag(_ value: String?) -> String? {
        guard let value else { return nil }
        let trimmed = value.trimmingCharacters(in: .whitespaces)
        return matches(strongETagRegex, trimmed) ? trimmed : nil
    }

    static func isCoverSource(_ value: String?) -> Bool {
        guard let value, !value.contains("/../"), !value.contains("/./") else { return false }
        return matches(coverSourceRegex, value)
    }

    static func serverURL(base: String, route: String) -> String {
        var trimmed = base.trimmingCharacters(in: .whitespacesAndNewlines)
        while trimmed.hasSuffix("/") { trimmed.removeLast() }
        return trimmed + route
    }

    /// Makes one segment safe on FAT and APFS: drops `\/:*?"<>|` and control
    /// characters, trailing dots and spaces, and truncates UTF-8 length with a short hash.
    static func sanitizeName(_ name: String) -> String {
        let forbidden: Set<Unicode.Scalar> = ["\\", "/", ":", "*", "?", "\"", "<", ">", "|"]
        var scalars: [Unicode.Scalar] = []
        scalars.reserveCapacity(name.unicodeScalars.count)
        for scalar in name.unicodeScalars {
            if scalar.value < 0x20 || scalar.value == 0x7f || forbidden.contains(scalar) { continue }
            scalars.append(scalar)
        }
        while let last = scalars.last, last == "." || last == " " {
            scalars.removeLast()
        }
        var cleaned = String(String.UnicodeScalarView(scalars))
        if cleaned.isEmpty { cleaned = "_" }
        if cleaned.utf8.count <= maxNameBytes { return cleaned }
        return truncate(cleaned, original: name)
    }

    private static func truncate(_ cleaned: String, original: String) -> String {
        let hash = "~" + shortHash(original)
        var extensionPart = ""
        var stem = cleaned
        if let dot = cleaned.lastIndex(of: "."), dot > cleaned.startIndex {
            let ext = String(cleaned[dot...])
            if ext.utf8.count <= maxKeptExtensionBytes {
                extensionPart = ext
                stem = String(cleaned[..<dot])
            }
        }
        let budget = maxNameBytes - hash.utf8.count - extensionPart.utf8.count
        var kept: [Unicode.Scalar] = []
        var used = 0
        for scalar in stem.unicodeScalars {
            let size = scalar.utf8.count
            if used + size > budget { break }
            kept.append(scalar)
            used += size
        }
        while let last = kept.last, last == " " || last == "." {
            kept.removeLast()
        }
        return String(String.UnicodeScalarView(kept)) + hash + extensionPart
    }

    static func storedPath(treePath: String, usedStoredPaths: [String]) -> String {
        let rawSegments = treePath.split(separator: "/", omittingEmptySubsequences: false).map(String.init)
        var segments: [String] = []
        segments.reserveCapacity(rawSegments.count)
        for (index, raw) in rawSegments.enumerated() {
            var segment = sanitizeName(raw)
            if index == 0, matches(reservedRootNameRegex, segment) {
                segment = sanitizeName("_" + segment)
            }
            segments.append(segment)
        }
        var used = Set<String>()
        for value in usedStoredPaths {
            let key = value.lowercased()
            used.insert(key)
            used.insert(key + partSuffix)
        }
        let candidate = segments.joined(separator: "/")
        if !collides(candidate, used: used) { return candidate }

        let parent: String
        let name: String
        if let slash = candidate.lastIndex(of: "/") {
            parent = String(candidate[...slash])
            name = String(candidate[candidate.index(after: slash)...])
        } else {
            parent = ""
            name = candidate
        }
        let stem: String
        let ext: String
        if let dot = name.lastIndex(of: "."), dot > name.startIndex {
            stem = String(name[..<dot])
            ext = String(name[dot...])
        } else {
            stem = name
            ext = ""
        }
        var counter = 2
        while true {
            let suffix = " (\(counter))"
            var nextName = sanitizeName(stem + suffix + ext)
            if !nextName.hasSuffix(suffix + ext) {
                nextName = sanitizeName(shortHash(treePath) + suffix + ext)
            }
            let next = parent + nextName
            if !collides(next, used: used) { return next }
            counter += 1
        }
    }

    private static func collides(_ candidate: String, used: Set<String>) -> Bool {
        let key = candidate.lowercased()
        if used.contains(key) || used.contains(key + partSuffix) { return true }
        if key.hasSuffix(partSuffix) {
            let stripped = String(key.dropLast(partSuffix.count))
            if used.contains(stripped) { return true }
        }
        return false
    }

    static func mimeType(for name: String) -> String {
        let lower = name.lowercased()
        guard let dot = lower.lastIndex(of: ".") else { return "application/octet-stream" }
        let ext = String(lower[lower.index(after: dot)...])
        switch ext {
        case "mp3": return "audio/mpeg"
        case "m4a", "m4b", "mp4a": return "audio/mp4"
        case "aac": return "audio/aac"
        case "flac": return "audio/flac"
        case "wav": return "audio/wav"
        case "ogg", "oga", "opus": return "audio/ogg"
        case "weba", "webm": return "audio/webm"
        case "mka": return "audio/x-matroska"
        case "vtt": return "text/vtt"
        case "srt": return "application/x-subrip"
        case "lrc", "txt", "ass", "ssa": return "text/plain"
        case "json": return "application/json"
        case "jpg", "jpeg": return "image/jpeg"
        case "png": return "image/png"
        case "webp": return "image/webp"
        case "gif": return "image/gif"
        case "avif": return "image/avif"
        case "bmp": return "image/bmp"
        case "pdf": return "application/pdf"
        default: return "application/octet-stream"
        }
    }

    static func coverExtension(contentType: String?, route: String?) -> String {
        let type = (contentType ?? "").split(separator: ";").first?
            .trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
        switch type {
        case "image/jpeg", "image/jpg": return "jpg"
        case "image/png": return "png"
        case "image/webp": return "webp"
        case "image/gif": return "gif"
        case "image/avif": return "avif"
        default: break
        }
        let path = (route ?? "").split(whereSeparator: { $0 == "?" || $0 == "#" }).first.map(String.init) ?? ""
        if let dot = path.lastIndex(of: ".") {
            let slash = path.lastIndex(of: "/")
            if slash == nil || dot > slash! {
                let ext = String(path[path.index(after: dot)...]).lowercased()
                switch ext {
                case "jpg", "jpeg": return "jpg"
                case "png", "webp", "gif", "avif": return ext
                default: break
                }
            }
        }
        return "jpg"
    }

    static func shortHash(_ value: String) -> String {
        let digest = SHA256.hash(data: Data(value.utf8))
        let hex = digest.map { String(format: "%02x", $0) }.joined()
        return String(hex.prefix(hashChars))
    }

    static func fullHash(_ value: String) -> String {
        let digest = SHA256.hash(data: Data(value.utf8))
        return digest.map { String(format: "%02x", $0) }.joined()
    }

    static func parentOf(_ path: String) -> String {
        guard let slash = path.lastIndex(of: "/") else { return "" }
        return String(path[..<slash])
    }

    static func nameOf(_ path: String) -> String {
        guard let slash = path.lastIndex(of: "/") else { return path }
        return String(path[path.index(after: slash)...])
    }

    static func join(_ parent: String, _ name: String) -> String {
        parent.isEmpty ? name : "\(parent)/\(name)"
    }

    private static func matches(_ regex: NSRegularExpression, _ value: String) -> Bool {
        regex.firstMatch(in: value, range: NSRange(value.startIndex..., in: value)) != nil
    }
}

/// Public `manifest.json` in a work's folder. Never holds user, server URL, server ids, or routes.
final class OfflineManifest {
    static let version = 1
    static let statePending = "pending"
    static let stateComplete = "complete"
    static let stateFailed = "failed"

    final class FileEntry {
        let treePath: String
        var storedPath: String
        var size: Int64?
        let kind: String
        var state: String
        var lyrics: [String]?
        var parsedLyrics: String?

        init(treePath: String, storedPath: String, kind: String) {
            self.treePath = treePath
            self.storedPath = storedPath
            self.kind = kind
            self.state = OfflineManifest.statePending
        }

        var isComplete: Bool { state == OfflineManifest.stateComplete }

        func toJson() -> [String: Any] {
            var json: [String: Any] = [
                "treePath": treePath,
                "storedPath": storedPath,
                "kind": kind,
                "state": state,
            ]
            json["size"] = size.map { NSNumber(value: $0) } ?? NSNull()
            if let lyrics { json["lyrics"] = lyrics }
            if let parsedLyrics { json["parsedLyrics"] = parsedLyrics }
            return json
        }

        static func parse(_ json: [String: Any]?) -> FileEntry? {
            guard let json,
                  let treePath = OfflineJson.string(json, "treePath"),
                  let storedPath = OfflineJson.string(json, "storedPath"),
                  let kind = OfflineJson.string(json, "kind"),
                  let state = OfflineJson.string(json, "state"),
                  OfflinePaths.isTreePath(treePath),
                  OfflinePaths.isSafeRelativePath(storedPath),
                  OfflineManifest.isKind(kind),
                  state == statePending || state == stateComplete || state == stateFailed
            else { return nil }
            let entry = FileEntry(treePath: treePath, storedPath: storedPath, kind: kind)
            if let size = OfflineJson.int64(json, "size"), size >= 0 { entry.size = size }
            entry.state = state
            entry.lyrics = OfflineJson.strings(json, "lyrics")
            if let parsed = OfflineJson.string(json, "parsedLyrics"), OfflinePaths.isSafeRelativePath(parsed) {
                entry.parsedLyrics = parsed
            }
            return entry
        }
    }

    let primaryCode: String
    var downloadedAt: String
    var work: [String: Any]
    var cover: String?
    var files: [FileEntry] = []

    init(primaryCode: String, downloadedAt: String, work: [String: Any]) {
        self.primaryCode = primaryCode
        self.downloadedAt = downloadedAt
        self.work = work
    }

    func file(_ treePath: String) -> FileEntry? {
        files.first { $0.treePath == treePath }
    }

    func storedPaths() -> [String] {
        var result: [String] = []
        for entry in files {
            result.append(entry.storedPath)
            if let parsed = entry.parsedLyrics { result.append(parsed) }
        }
        if let cover { result.append(cover) }
        return result
    }

    static func parsedLyricsPath(_ number: Int) -> String {
        "\(OfflinePaths.privateDir)/lyrics/\(number).json"
    }

    func nextParsedLyricsNumber() -> Int {
        var next = 1
        for entry in files {
            guard let parsed = entry.parsedLyrics else { continue }
            let name = OfflinePaths.nameOf(parsed)
            let stem = name.split(separator: ".").first.map(String.init) ?? name
            if let num = Int(stem) { next = max(next, num + 1) }
        }
        return next
    }

    func completeCount() -> Int {
        files.reduce(0) { $0 + ($1.isComplete ? 1 : 0) }
    }

    func allComplete() -> Bool {
        !files.isEmpty && completeCount() == files.count
    }

    func copy() -> OfflineManifest? {
        guard let data = try? OfflineJson.serialize(toJson()) else { return nil }
        return OfflineManifest.parse(data)
    }

    func toJson() -> [String: Any] {
        var json: [String: Any] = [
            "version": Self.version,
            "primaryCode": primaryCode,
            "downloadedAt": downloadedAt,
            "work": work,
            "files": files.map { $0.toJson() },
        ]
        json["cover"] = cover ?? NSNull()
        return json
    }

    static func parse(_ data: Data) -> OfflineManifest? {
        guard let json = OfflineJson.parseObject(data),
              let version = OfflineJson.int64(json, "version"), version == Int64(Self.version),
              let code = OfflineJson.string(json, "primaryCode"), OfflinePaths.isWorkCode(code),
              let fileArray = OfflineJson.array(json, "files")
        else { return nil }
        let manifest = OfflineManifest(
            primaryCode: code,
            downloadedAt: OfflineJson.string(json, "downloadedAt", default: ""),
            work: OfflineJson.object(json, "work") ?? [:]
        )
        if let cover = OfflineJson.string(json, "cover"),
           OfflinePaths.isSafeRelativePath(cover), !cover.contains("/") {
            manifest.cover = cover
        }
        for item in fileArray {
            guard let entry = FileEntry.parse(item as? [String: Any]) else { continue }
            if manifest.file(entry.treePath) == nil { manifest.files.append(entry) }
        }
        return manifest
    }

    static func isKind(_ kind: String?) -> Bool {
        kind == "audio" || kind == "text"
    }
}

/// Private `offline/index.json`: known locations and cached summaries of downloaded works.
final class OfflineIndex {
    static let version = 1
    static let privateId = "private"
    static let treePrefix = "tree-"

    final class Location {
        let id: String
        let uri: String?
        var label: String?

        init(id: String, uri: String?, label: String?) {
            self.id = id
            self.uri = uri
            self.label = label
        }

        var isTree: Bool { id.hasPrefix(OfflineIndex.treePrefix) }

        func toJson() -> [String: Any] {
            var json: [String: Any] = ["id": id]
            if let uri { json["uri"] = uri }
            if let label { json["label"] = label }
            return json
        }

        func toContract() -> [String: Any] {
            if isTree {
                return [
                    "kind": "tree",
                    "uri": uri ?? "",
                    "label": label ?? "",
                ]
            }
            return ["kind": id]
        }

        static func parse(_ json: [String: Any]?) -> Location? {
            guard let json, let id = OfflineJson.string(json, "id") else { return nil }
            if id == OfflineIndex.privateId { return Location(id: id, uri: nil, label: nil) }
            guard id.hasPrefix(OfflineIndex.treePrefix),
                  let uri = OfflineJson.string(json, "uri"), !uri.isEmpty
            else { return nil }
            return Location(id: id, uri: uri, label: OfflineJson.string(json, "label", default: ""))
        }
    }

    final class Work {
        var location: String
        var bytes: Int64 = 0
        var state: String?
        var title: String = ""
        var circle: String = ""
        var fileCount: Int = 0
        var completeFileCount: Int = 0
        var totalBytes: Int64?
        var hasCover: Bool = false
        var downloadedAt: String = ""
        var serverUnavailable: String?

        init(location: String) {
            self.location = location
        }

        func toJson() -> [String: Any] {
            var json: [String: Any] = [
                "location": location,
                "bytes": NSNumber(value: bytes),
                "title": title,
                "circle": circle,
                "fileCount": fileCount,
                "completeFileCount": completeFileCount,
                "hasCover": hasCover,
                "downloadedAt": downloadedAt,
            ]
            json["state"] = state ?? NSNull()
            json["totalBytes"] = totalBytes.map { NSNumber(value: $0) } ?? NSNull()
            json["serverUnavailable"] = serverUnavailable ?? NSNull()
            return json
        }

        static func parse(_ json: [String: Any]?) -> Work? {
            guard let json, let location = OfflineJson.string(json, "location") else { return nil }
            let work = Work(location: location)
            work.bytes = OfflineJson.int64(json, "bytes") ?? 0
            work.state = OfflineJson.string(json, "state")
            work.title = OfflineJson.string(json, "title", default: "")
            work.circle = OfflineJson.string(json, "circle", default: "")
            work.fileCount = Int(OfflineJson.int64(json, "fileCount") ?? 0)
            work.completeFileCount = Int(OfflineJson.int64(json, "completeFileCount") ?? 0)
            work.totalBytes = OfflineJson.int64(json, "totalBytes")
            work.hasCover = OfflineJson.bool(json, "hasCover", default: false)
            work.downloadedAt = OfflineJson.string(json, "downloadedAt", default: "")
            work.serverUnavailable = OfflineJson.string(json, "serverUnavailable")
            return work
        }
    }

    var locations: [Location] = []
    var works: [String: Work] = [:]
    /// Works removed while their location was out of reach, as codes by location id: their files are
    /// deleted once the location is back, and until then a scan does not take them in again.
    var removals: [String: [String]] = [:]

    func addRemoval(_ locationId: String, _ code: String) {
        var codes = removals[locationId] ?? []
        if !codes.contains(code) { codes.append(code) }
        removals[locationId] = codes
    }

    func removalPending(_ locationId: String, _ code: String) -> Bool {
        removals[locationId]?.contains(code) ?? false
    }

    func location(_ id: String) -> Location? {
        locations.first { $0.id == id }
    }

    func treeByUri(_ uri: String) -> Location? {
        locations.first { $0.uri == uri }
    }

    func nextTreeId() -> String {
        var next = 1
        for location in locations where location.id.hasPrefix(Self.treePrefix) {
            if let num = Int(location.id.dropFirst(Self.treePrefix.count)) {
                next = max(next, num + 1)
            }
        }
        return "\(Self.treePrefix)\(next)"
    }

    func hasWorks(in locationId: String) -> Bool {
        works.values.contains { $0.location == locationId }
    }

    func toJson() -> [String: Any] {
        var worksJson: [String: Any] = [:]
        for (code, work) in works { worksJson[code] = work.toJson() }
        var json: [String: Any] = [
            "version": Self.version,
            "locations": locations.map { $0.toJson() },
            "works": worksJson,
        ]
        if !removals.isEmpty { json["removals"] = removals }
        return json
    }

    static func parse(_ data: Data) -> OfflineIndex? {
        guard let json = OfflineJson.parseObject(data),
              let version = OfflineJson.int64(json, "version"), version == Int64(Self.version),
              let locationArray = OfflineJson.array(json, "locations"),
              let workDict = OfflineJson.object(json, "works")
        else { return nil }
        let index = OfflineIndex()
        for item in locationArray {
            if let location = Location.parse(item as? [String: Any]), index.location(location.id) == nil {
                index.locations.append(location)
            }
        }
        for (code, raw) in workDict {
            if OfflinePaths.isWorkCode(code),
               let work = Work.parse(raw as? [String: Any]),
               index.location(work.location) != nil {
                index.works[code] = work
            }
        }
        for (locationId, raw) in OfflineJson.object(json, "removals") ?? [:] {
            guard index.location(locationId) != nil, let codes = raw as? [Any] else { continue }
            for case let code as String in codes where OfflinePaths.isWorkCode(code) {
                index.addRemoval(locationId, code)
            }
        }
        return index
    }
}

/// Private `offline/works/<code>.json`: owner, detail snapshot, server mappings, and pending job state.
final class OfflineRecord {
    struct Owner: Equatable {
        let serverUrl: String
        let userId: Int64

        init(serverUrl: String, userId: Int64) {
            self.serverUrl = OfflineRecord.normalizeServer(serverUrl)
            self.userId = userId
        }

        func toJson() -> [String: Any] {
            ["serverUrl": serverUrl, "userId": NSNumber(value: userId)]
        }

        static func parse(_ json: [String: Any]?) -> Owner? {
            guard let json,
                  let serverUrl = OfflineJson.string(json, "serverUrl"),
                  !serverUrl.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                  let userId = OfflineJson.int64(json, "userId")
            else { return nil }
            return Owner(serverUrl: serverUrl, userId: userId)
        }
    }

    final class JobFile {
        var source: String?
        var parsedSource: String?
        var parsedDone: Bool = false
        var expectedSize: Int64?
        /// The server's strong ETag for the bytes in the part file; a part without one is not resumed.
        var version: String?
        var error: String?
        var partBytes: Int64 = 0

        func toJson() -> [String: Any] {
            var json: [String: Any] = [
                "parsedDone": parsedDone,
                "partBytes": NSNumber(value: partBytes),
            ]
            json["source"] = source ?? NSNull()
            json["parsedLyrics"] = parsedSource ?? NSNull()
            json["expectedSize"] = expectedSize.map { NSNumber(value: $0) } ?? NSNull()
            json["version"] = version ?? NSNull()
            json["error"] = error ?? NSNull()
            return json
        }

        static func parse(_ json: [String: Any]?) -> JobFile? {
            guard let json else { return nil }
            let file = JobFile()
            if let source = OfflineJson.string(json, "source"), OfflinePaths.isDownloadSource(source) {
                file.source = source
            }
            if let parsed = OfflineJson.string(json, "parsedLyrics"), OfflinePaths.isLyricsSource(parsed) {
                file.parsedSource = parsed
            }
            file.parsedDone = OfflineJson.bool(json, "parsedDone", default: false)
            if let expected = OfflineJson.int64(json, "expectedSize"), expected >= 0 {
                file.expectedSize = expected
            }
            file.version = OfflinePaths.strongETag(OfflineJson.string(json, "version"))
            file.error = OfflineJson.string(json, "error")
            if let part = OfflineJson.int64(json, "partBytes"), part >= 0 {
                file.partBytes = part
            }
            return file
        }
    }

    let primaryCode: String
    var owner: Owner?
    var detail: Any?
    var servers: [String: Any] = [:]
    var paused: Bool = false
    var queuedAt: Int64 = 0
    var error: String?
    var coverSource: String?
    var coverDone: Bool = false
    var files: [String: JobFile] = [:]

    init(primaryCode: String) {
        self.primaryCode = primaryCode
    }

    func toJson() -> [String: Any] {
        var fileJson: [String: Any] = [:]
        for (treePath, file) in files { fileJson[treePath] = file.toJson() }
        var job: [String: Any] = [
            "paused": paused,
            "queuedAt": NSNumber(value: queuedAt),
            "coverDone": coverDone,
            "files": fileJson,
        ]
        job["error"] = error ?? NSNull()
        job["cover"] = coverSource ?? NSNull()

        var json: [String: Any] = [
            "primaryCode": primaryCode,
            "servers": servers,
            "job": job,
        ]
        json["owner"] = owner?.toJson() ?? NSNull()
        json["detail"] = detail ?? NSNull()
        return json
    }

    static func parse(_ data: Data) -> OfflineRecord? {
        guard let json = OfflineJson.parseObject(data),
              let code = OfflineJson.string(json, "primaryCode"), OfflinePaths.isWorkCode(code)
        else { return nil }
        let record = OfflineRecord(primaryCode: code)
        record.owner = Owner.parse(OfflineJson.object(json, "owner"))
        if let rawDetail = json["detail"], !(rawDetail is NSNull) {
            record.detail = rawDetail
        }
        if let servers = OfflineJson.object(json, "servers") {
            record.servers = servers
        }
        if let job = OfflineJson.object(json, "job") {
            record.paused = OfflineJson.bool(job, "paused", default: false)
            record.queuedAt = OfflineJson.int64(job, "queuedAt") ?? 0
            record.error = OfflineJson.string(job, "error")
            if let cover = OfflineJson.string(job, "cover"), OfflinePaths.isCoverSource(cover) {
                record.coverSource = cover
            }
            record.coverDone = OfflineJson.bool(job, "coverDone", default: false)
            if let fileDict = OfflineJson.object(job, "files") {
                for (treePath, raw) in fileDict {
                    if OfflinePaths.isTreePath(treePath), let jf = JobFile.parse(raw as? [String: Any]) {
                        record.files[treePath] = jf
                    }
                }
            }
        }
        return record
    }

    static func normalizeServer(_ value: String?) -> String {
        var result = (value ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        while result.hasSuffix("/") { result.removeLast() }
        return result
    }
}

/// Private `offline/moves.json`: crash-safe journal for moves between download locations.
final class OfflineMoves {
    static let version = 1
    static let queued = "queued"
    static let copying = "copying"
    static let cancelling = "cancelling"
    static let failed = "failed"
    static let switched = "switched"
    static let discard = "discard"

    final class Move {
        var from: String
        var to: String
        var fromUri: String?
        var toUri: String?
        var phase: String = OfflineMoves.queued
        var error: String?
        var partial: Bool = false
        var copiedBytes: Int64 = 0
        var totalBytes: Int64 = 0
        var queuedAt: Int64 = 0

        init(from: String, fromUri: String?, to: String, toUri: String?) {
            self.from = from
            self.fromUri = fromUri
            self.to = to
            self.toUri = toUri
        }

        var holdsWork: Bool {
            phase == OfflineMoves.queued || phase == OfflineMoves.copying || phase == OfflineMoves.cancelling
        }

        var visible: Bool {
            holdsWork || phase == OfflineMoves.failed
        }

        var leavesPartial: Bool {
            phase == OfflineMoves.discard || (phase == OfflineMoves.failed && partial)
        }

        func toJson() -> [String: Any] {
            var json: [String: Any] = [
                "from": from,
                "to": to,
                "phase": phase,
                "partial": partial,
                "copiedBytes": NSNumber(value: copiedBytes),
                "totalBytes": NSNumber(value: totalBytes),
                "queuedAt": NSNumber(value: queuedAt),
            ]
            json["fromUri"] = fromUri ?? NSNull()
            json["toUri"] = toUri ?? NSNull()
            json["error"] = error ?? NSNull()
            return json
        }

        static func parse(_ json: [String: Any]?) -> Move? {
            guard let json,
                  let from = OfflineJson.string(json, "from"),
                  let to = OfflineJson.string(json, "to"),
                  let phase = OfflineJson.string(json, "phase"),
                  from != to,
                  OfflineMoves.isPhase(phase)
            else { return nil }
            let move = Move(
                from: from,
                fromUri: OfflineJson.string(json, "fromUri"),
                to: to,
                toUri: OfflineJson.string(json, "toUri")
            )
            move.phase = phase
            move.error = OfflineJson.string(json, "error")
            move.partial = OfflineJson.bool(json, "partial", default: false)
            move.copiedBytes = max(0, OfflineJson.int64(json, "copiedBytes") ?? 0)
            move.totalBytes = max(0, OfflineJson.int64(json, "totalBytes") ?? 0)
            move.queuedAt = OfflineJson.int64(json, "queuedAt") ?? 0
            return move
        }
    }

    var moves: [String: Move] = [:]

    static func isPhase(_ phase: String) -> Bool {
        phase == queued || phase == copying || phase == cancelling ||
            phase == failed || phase == switched || phase == discard
    }

    func toJson() -> [String: Any] {
        var entries: [String: Any] = [:]
        for (code, move) in moves { entries[code] = move.toJson() }
        return ["version": Self.version, "moves": entries]
    }

    static func parse(_ data: Data) -> OfflineMoves? {
        guard let json = OfflineJson.parseObject(data),
              let version = OfflineJson.int64(json, "version"), version == Int64(Self.version),
              let entries = OfflineJson.object(json, "moves")
        else { return nil }
        let result = OfflineMoves()
        for (code, raw) in entries {
            if OfflinePaths.isWorkCode(code), let move = Move.parse(raw as? [String: Any]) {
                result.moves[code] = move
            }
        }
        return result
    }
}

/// Crash-safe private metadata writes via `<name>.tmp` + fsync + atomic replace, with `.tmp` fallback on read.
enum OfflineMetadataFiles {
    static let maxMetadataBytes = 64 * 1024 * 1024

    static func excludeFromBackup(_ url: URL) {
        var mutable = url
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? mutable.setResourceValues(values)
    }

    static func writePrivate(to fileURL: URL, data: Data) throws {
        let fm = FileManager.default
        let parent = fileURL.deletingLastPathComponent()
        if !fm.fileExists(atPath: parent.path) {
            try fm.createDirectory(at: parent, withIntermediateDirectories: true)
            excludeFromBackup(parent)
        }
        let tmpURL = URL(fileURLWithPath: fileURL.path + OfflinePaths.tmpSuffix)
        if fm.fileExists(atPath: tmpURL.path) {
            try? fm.removeItem(at: tmpURL)
        }
        do {
            try data.write(to: tmpURL, options: [.completeFileProtectionUntilFirstUserAuthentication])
            // Flush to storage before atomic replace.
            if let handle = try? FileHandle(forUpdating: tmpURL) {
                try? handle.synchronize()
                try? handle.close()
            }
            excludeFromBackup(tmpURL)
            _ = try fm.replaceItemAt(fileURL, withItemAt: tmpURL)
        } catch {
            // A copy that never became the file must not be read back as if it had.
            try? fm.removeItem(at: tmpURL)
            throw error
        }
        excludeFromBackup(fileURL)
    }

    static func readPrivate<T>(from fileURL: URL, parse: (Data) -> T?) -> T? {
        if let data = readPrivateData(fileURL), let parsed = parse(data) {
            return parsed
        }
        let tmpURL = URL(fileURLWithPath: fileURL.path + OfflinePaths.tmpSuffix)
        if let data = readPrivateData(tmpURL), let parsed = parse(data) {
            return parsed
        }
        return nil
    }

    private static func readPrivateData(_ fileURL: URL) -> Data? {
        let fm = FileManager.default
        var isDir: ObjCBool = false
        guard fm.fileExists(atPath: fileURL.path, isDirectory: &isDir), !isDir.boolValue else { return nil }
        if let attrs = try? fm.attributesOfItem(atPath: fileURL.path),
           let size = attrs[.size] as? NSNumber,
           size.intValue > maxMetadataBytes {
            return nil
        }
        return try? Data(contentsOf: fileURL)
    }

    static func write(root: OfflineRoot, parent: String, name: String, data: Data) throws {
        try root.writeFileAtomically(parent: parent, name: name, data: data)
    }

    static func read<T>(root: OfflineRoot, parent: String, name: String, parse: (Data) -> T?) throws -> T? {
        let mainPath = OfflinePaths.join(parent, name)
        if let data = try root.readFileData(mainPath, maxBytes: maxMetadataBytes), let parsed = parse(data) {
            return parsed
        }
        let tmpPath = OfflinePaths.join(parent, name + OfflinePaths.tmpSuffix)
        if let data = try root.readFileData(tmpPath, maxBytes: maxMetadataBytes), let parsed = parse(data) {
            return parsed
        }
        return nil
    }
}
