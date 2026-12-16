import Foundation
import WebKit

/// Serves downloaded files for `kikoto-asset://offline/_kikoto_offline/...`.
/// Every URL is decoded per segment and looked up exactly in the work's manifest;
/// it is never joined onto the filesystem. Audio files stream in 64 KB chunks
/// off the main queue so large files seek smoothly without buffering in memory.
final class OfflineUrlServer {
    static let offlineHost = "offline"
    static let prefix = "/_kikoto_offline/"

    private static let chunkBytes = 64 * 1024
    private static let singleRangeRegex = try! NSRegularExpression(
        pattern: "^bytes\\s*=\\s*(\\d*)\\s*-\\s*(\\d*)\\s*$",
        options: .caseInsensitive
    )

    struct Target: Equatable {
        let code: String
        let kind: String
        let treePath: String?
    }

    enum ByteRange: Equatable {
        case full
        case partial(start: Int64, end: Int64)
        case unsatisfiable
    }

    private final class ActiveTask {
        let schemeTask: WKURLSchemeTask
        private let lock = NSLock()
        private var stopped = false

        init(schemeTask: WKURLSchemeTask) {
            self.schemeTask = schemeTask
        }

        var isStopped: Bool {
            lock.lock()
            defer { lock.unlock() }
            return stopped
        }

        func markStopped() {
            lock.lock()
            stopped = true
            lock.unlock()
        }
    }

    private let ioQueue = DispatchQueue(label: "com.yexca.kikoto.offline.urlserver", qos: .userInitiated, attributes: .concurrent)
    // Touched only on the main queue (WKURLSchemeHandler start/stop and response delivery).
    private var activeTasks: [ObjectIdentifier: ActiveTask] = [:]

    static func isOfflineURL(_ url: URL) -> Bool {
        url.scheme?.lowercased() == KikotoAssetSchemeHandler.scheme &&
            url.host?.lowercased() == offlineHost
    }

    /// Parses `kikoto-asset://offline/_kikoto_offline/<code>/(file|lyrics|cover)/...`.
    static func parse(_ url: URL) -> Target? {
        guard isOfflineURL(url),
              let components = URLComponents(url: url, resolvingAgainstBaseURL: false),
              components.fragment == nil
        else { return nil }
        let rawPath = components.percentEncodedPath
        guard rawPath.hasPrefix(prefix) else { return nil }
        let rest = String(rawPath.dropFirst(prefix.count))
        let rawSegments = rest.split(separator: "/", omittingEmptySubsequences: false).map(String.init)
        guard rawSegments.count >= 2 else { return nil }
        guard let code = decodeSegment(rawSegments[0]), OfflinePaths.isWorkCode(code) else { return nil }
        let kind = rawSegments[1]
        if kind == "cover" {
            return rawSegments.count == 2 ? Target(code: code, kind: kind, treePath: nil) : nil
        }
        guard kind == "file" || kind == "lyrics", rawSegments.count >= 3 else { return nil }
        var decodedSegments: [String] = []
        decodedSegments.reserveCapacity(rawSegments.count - 2)
        for index in 2..<rawSegments.count {
            guard let segment = decodeSegment(rawSegments[index]),
                  !segment.isEmpty, segment != ".", segment != "..", !segment.contains("/")
            else { return nil }
            decodedSegments.append(segment)
        }
        let treePath = decodedSegments.joined(separator: "/")
        return OfflinePaths.isTreePath(treePath) ? Target(code: code, kind: kind, treePath: treePath) : nil
    }

    /// Percent-decodes one URI segment as `encodeURIComponent` wrote it; `+` stays `+`.
    static func decodeSegment(_ raw: String) -> String? {
        let utf8 = Array(raw.utf8)
        var bytes: [UInt8] = []
        bytes.reserveCapacity(utf8.count)
        var index = 0
        while index < utf8.count {
            let byte = utf8[index]
            if byte == UInt8(ascii: "%") {
                guard index + 2 < utf8.count,
                      let high = hexDigit(utf8[index + 1]),
                      let low = hexDigit(utf8[index + 2])
                else { return nil }
                bytes.append((high << 4) | low)
                index += 3
            } else {
                bytes.append(byte)
                index += 1
            }
        }
        return String(bytes: bytes, encoding: .utf8)
    }

    private static func hexDigit(_ byte: UInt8) -> UInt8? {
        switch byte {
        case UInt8(ascii: "0")...UInt8(ascii: "9"): return byte - UInt8(ascii: "0")
        case UInt8(ascii: "a")...UInt8(ascii: "f"): return byte - UInt8(ascii: "a") + 10
        case UInt8(ascii: "A")...UInt8(ascii: "F"): return byte - UInt8(ascii: "A") + 10
        default: return nil
        }
    }

    static func requestedRange(_ header: String?, size: Int64) -> ByteRange {
        guard let header else { return .full }
        let trimmed = header.trimmingCharacters(in: .whitespacesAndNewlines)
        let nsRange = NSRange(trimmed.startIndex..., in: trimmed)
        guard let match = singleRangeRegex.firstMatch(in: trimmed, range: nsRange),
              let firstRange = Range(match.range(at: 1), in: trimmed),
              let lastRange = Range(match.range(at: 2), in: trimmed)
        else { return .full }
        let first = String(trimmed[firstRange])
        let last = String(trimmed[lastRange])
        if first.isEmpty {
            guard !last.isEmpty, let suffix = Int64(last) else { return .full }
            if suffix == 0 || size == 0 { return .unsatisfiable }
            return .partial(start: max(0, size - suffix), end: size - 1)
        }
        guard let start = Int64(first) else { return .full }
        if start >= size { return .unsatisfiable }
        let end: Int64
        if last.isEmpty {
            end = size - 1
        } else {
            guard let parsedEnd = Int64(last) else { return .full }
            end = min(parsedEnd, size - 1)
        }
        if end < start { return .full }
        return .partial(start: start, end: end)
    }

    /// Starts serving an offline `WKURLSchemeTask`. Must be called on the main queue.
    func start(schemeTask: WKURLSchemeTask, library: OfflineLibrary, appOrigin: String) {
        let taskKey = ObjectIdentifier(schemeTask)
        let active = ActiveTask(schemeTask: schemeTask)
        activeTasks[taskKey] = active

        let request = schemeTask.request
        guard let url = request.url else {
            respondEmpty(active: active, key: taskKey, url: URL(string: "kikoto-asset://offline/")!, status: 404, headers: baseHeaders(appOrigin: appOrigin))
            return
        }
        let method = (request.httpMethod ?? "GET").uppercased()
        guard let target = Self.parse(url) else {
            respondEmpty(active: active, key: taskKey, url: url, status: 404, headers: baseHeaders(appOrigin: appOrigin))
            return
        }
        guard method == "GET" || method == "HEAD" else {
            var headers = baseHeaders(appOrigin: appOrigin)
            headers["Allow"] = "GET, HEAD"
            headers["Content-Type"] = "text/plain; charset=utf-8"
            headers["Content-Length"] = "0"
            respondEmpty(active: active, key: taskKey, url: url, status: 405, headers: headers)
            return
        }

        let rangeHeader = request.value(forHTTPHeaderField: "Range")
        ioQueue.async { [weak self] in
            guard let self, !active.isStopped else { return }
            self.serveOnIO(
                active: active,
                key: taskKey,
                url: url,
                target: target,
                method: method,
                rangeHeader: rangeHeader,
                library: library,
                appOrigin: appOrigin
            )
        }
    }

    /// Stops serving an offline `WKURLSchemeTask`. Must be called on the main queue.
    func stop(schemeTask: WKURLSchemeTask) {
        let key = ObjectIdentifier(schemeTask)
        guard let active = activeTasks.removeValue(forKey: key) else { return }
        active.markStopped()
    }

    private func serveOnIO(
        active: ActiveTask,
        key: ObjectIdentifier,
        url: URL,
        target: Target,
        method: String,
        rangeHeader: String?,
        library: OfflineLibrary,
        appOrigin: String
    ) {
        let served: OfflineLibrary.Served?
        let contentType: String
        switch target.kind {
        case "file":
            served = target.treePath.flatMap { library.file(code: target.code, treePath: $0) }
            contentType = served.map { OfflinePaths.mimeType(for: $0.name) } ?? "application/octet-stream"
        case "lyrics":
            served = target.treePath.flatMap { library.lyrics(code: target.code, treePath: $0) }
            contentType = "application/json; charset=utf-8"
        default:
            served = library.cover(code: target.code)
            contentType = served.map { OfflinePaths.mimeType(for: $0.name) } ?? "image/jpeg"
        }

        guard let served, let handle = try? served.root.openReadHandle(served.path) else {
            DispatchQueue.main.async {
                self.respondEmpty(active: active, key: key, url: url, status: 404, headers: self.baseHeaders(appOrigin: appOrigin))
            }
            return
        }
        defer { handle.close() }

        let size = handle.size
        var headers = baseHeaders(appOrigin: appOrigin)
        headers["Accept-Ranges"] = "bytes"
        headers["Cache-Control"] = "no-store"
        headers["Content-Type"] = contentType

        let byteRange = Self.requestedRange(rangeHeader, size: size)
        let status: Int
        let start: Int64
        let end: Int64
        switch byteRange {
        case .unsatisfiable:
            headers["Content-Range"] = "bytes */\(size)"
            headers["Content-Length"] = "0"
            DispatchQueue.main.async {
                self.respondEmpty(active: active, key: key, url: url, status: 416, headers: headers)
            }
            return
        case .full:
            status = 200
            start = 0
            end = size - 1
        case let .partial(s, e):
            status = 206
            start = s
            end = e
            headers["Content-Range"] = "bytes \(start)-\(end)/\(size)"
        }

        let contentLength = max(0, end - start + 1)
        headers["Content-Length"] = String(contentLength)

        if method == "HEAD" || contentLength == 0 {
            DispatchQueue.main.async {
                self.respondEmpty(active: active, key: key, url: url, status: status, headers: headers)
            }
            return
        }

        guard let response = HTTPURLResponse(
            url: url,
            statusCode: status,
            httpVersion: "HTTP/1.1",
            headerFields: headers
        ) else {
            DispatchQueue.main.async {
                self.failTask(active: active, key: key, error: URLError(.cannotDecodeRawData))
            }
            return
        }

        do {
            if start > 0 {
                try handle.fileHandle.seek(toOffset: UInt64(start))
            }
        } catch {
            DispatchQueue.main.async {
                self.respondEmpty(active: active, key: key, url: url, status: 404, headers: self.baseHeaders(appOrigin: appOrigin))
            }
            return
        }

        // Send headers before streaming chunks; wait on each main-queue delivery so
        // memory stays bounded to one chunk even for very large audio files.
        let sendHeadersOk = deliverSyncOnMain(active: active) {
            active.schemeTask.didReceive(response)
        }
        guard sendHeadersOk else { return }

        var remaining = contentLength
        while remaining > 0 {
            if active.isStopped { return }
            let toRead = Int(min(Int64(Self.chunkBytes), remaining))
            let chunk: Data
            do {
                chunk = try handle.fileHandle.read(upToCount: toRead) ?? Data()
            } catch {
                DispatchQueue.main.async {
                    self.failTask(active: active, key: key, error: URLError(.cannotOpenFile))
                }
                return
            }
            if chunk.isEmpty { break }
            remaining -= Int64(chunk.count)
            let sent = deliverSyncOnMain(active: active) {
                active.schemeTask.didReceive(chunk)
            }
            if !sent { return }
        }

        DispatchQueue.main.async {
            guard self.activeTasks.removeValue(forKey: key) != nil, !active.isStopped else { return }
            active.schemeTask.didFinish()
        }
    }

    private func deliverSyncOnMain(active: ActiveTask, _ block: () -> Void) -> Bool {
        var delivered = false
        DispatchQueue.main.sync {
            guard !active.isStopped else { return }
            block()
            delivered = true
        }
        return delivered
    }

    private func respondEmpty(active: ActiveTask, key: ObjectIdentifier, url: URL, status: Int, headers: [String: String]) {
        guard activeTasks.removeValue(forKey: key) != nil, !active.isStopped else { return }
        if let response = HTTPURLResponse(url: url, statusCode: status, httpVersion: "HTTP/1.1", headerFields: headers) {
            active.schemeTask.didReceive(response)
            active.schemeTask.didFinish()
        } else {
            active.schemeTask.didFailWithError(URLError(.resourceUnavailable))
        }
    }

    private func failTask(active: ActiveTask, key: ObjectIdentifier, error: Error) {
        guard activeTasks.removeValue(forKey: key) != nil, !active.isStopped else { return }
        active.schemeTask.didFailWithError(error)
    }

    private func baseHeaders(appOrigin: String) -> [String: String] {
        var headers: [String: String] = ["Cache-Control": "no-store"]
        if !appOrigin.isEmpty {
            headers["Access-Control-Allow-Origin"] = appOrigin
        }
        return headers
    }
}
