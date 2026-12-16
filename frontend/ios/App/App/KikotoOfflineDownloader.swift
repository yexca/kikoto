import Foundation

/// Downloads queued works one at a time and their files in order using an
/// ephemeral `URLSession`. Credentials come live from Keychain and UserDefaults
/// at request time and are never handed to background system daemons. Every
/// request and redirect hop is checked by `KikotoAssetRequestPolicy` and the
/// three allowed download routes.
final class OfflineDownloader {
    enum Outcome {
        case idle
        case retry
        case stopped
    }

    private static let readTimeout: TimeInterval = 60
    private static let maxRedirects = 3
    private static let maxAttempts = 3
    private static let maxSmallBodyBytes = 32 * 1024 * 1024

    private static let contentRangeRegex = try! NSRegularExpression(
        pattern: "^bytes\\s+(\\d+)\\s*-\\s*(\\d+)\\s*/\\s*(\\d+|\\*)$",
        options: .caseInsensitive
    )
    private static let unsatisfiedRangeRegex = try! NSRegularExpression(
        pattern: "^bytes\\s+\\*\\s*/\\s*(\\d+)$",
        options: .caseInsensitive
    )

    private enum RunError: Error {
        case fileFailure(String)
        case workFailure(String)
        case localFailure(treePath: String?)
        case networkFailure
        case aborted
    }

    private let library: OfflineLibrary

    init(library: OfflineLibrary) {
        self.library = library
    }

    func run(wifiOnly: Bool, stopped: @escaping () -> Bool) -> Outcome {
        while !stopped() {
            guard let job = library.nextJob() else { return .idle }
            let outcome: Outcome?
            defer { library.finishJob(job.code) }
            outcome = runJob(job, wifiOnly: wifiOnly, stopped: stopped)
            if let outcome { return outcome }
        }
        return .stopped
    }

    private func runJob(_ job: OfflineLibrary.Job, wifiOnly: Bool, stopped: @escaping () -> Bool) -> Outcome? {
        guard let credentials = library.credentialsFor(job.code) else { return nil }
        guard let policy = KikotoAssetRequestPolicy(serverURL: credentials.serverUrl, credential: credentials.token) else {
            library.failWork(code: job.code, error: OfflineError.needsLogin)
            return nil
        }

        let sessionDelegate = TransferDelegate()
        let delegateQueue = OperationQueue()
        delegateQueue.name = "com.yexca.kikoto.offline.downloader.delegate"
        delegateQueue.maxConcurrentOperationCount = 1

        let config = URLSessionConfiguration.ephemeral
        config.httpCookieAcceptPolicy = .never
        config.httpShouldSetCookies = false
        config.httpCookieStorage = nil
        config.urlCache = nil
        config.requestCachePolicy = .reloadIgnoringLocalCacheData
        config.timeoutIntervalForRequest = Self.readTimeout
        config.allowsCellularAccess = !wifiOnly
        config.allowsExpensiveNetworkAccess = !wifiOnly
        config.allowsConstrainedNetworkAccess = true

        let session = URLSession(configuration: config, delegate: sessionDelegate, delegateQueue: delegateQueue)
        defer { session.invalidateAndCancel() }

        let runner = JobRunner(
            library: library,
            job: job,
            policy: policy,
            serverUrl: credentials.serverUrl,
            session: session,
            delegate: sessionDelegate,
            stopped: stopped
        )

        do {
            if let coverSource = job.coverSource {
                do {
                    try runner.downloadCover(route: coverSource)
                } catch RunError.fileFailure {
                    library.completeCover(code: job.code, storedPath: nil)
                }
            }
            for item in job.items {
                try runner.checkContinue()
                if !item.complete {
                    do {
                        try runner.downloadFile(item)
                    } catch let RunError.fileFailure(code) {
                        library.failFile(code: job.code, treePath: item.treePath, error: code)
                        continue
                    }
                }
                if let parsedSource = item.parsedSource, let parsedPath = item.parsedPath {
                    do {
                        try runner.downloadParsedLyrics(item, route: parsedSource, parsedPath: parsedPath)
                    } catch RunError.fileFailure {
                        library.completeParsedLyrics(code: job.code, treePath: item.treePath, storedPath: nil)
                    }
                }
            }
            return nil
        } catch let RunError.workFailure(code) {
            library.failWork(code: job.code, error: code)
            return nil
        } catch RunError.aborted {
            return stopped() ? .stopped : nil
        } catch let RunError.localFailure(treePath) {
            if stopped() { return .stopped }
            if !library.checkLocation(job.code) || !library.shouldContinue(job.code) { return nil }
            if let treePath {
                library.failFile(code: job.code, treePath: treePath, error: OfflineError.io)
            } else {
                library.failWork(code: job.code, error: OfflineError.io)
            }
            return nil
        } catch RunError.networkFailure {
            if stopped() { return .stopped }
            if !library.shouldContinue(job.code) { return nil }
            library.waitForNetwork(job.code)
            return .retry
        } catch {
            if stopped() { return .stopped }
            if !library.shouldContinue(job.code) { return nil }
            library.waitForNetwork(job.code)
            return .retry
        }
    }

    // MARK: Per-Job Runner

    private final class JobRunner {
        let library: OfflineLibrary
        let job: OfflineLibrary.Job
        let policy: KikotoAssetRequestPolicy
        let serverUrl: String
        let session: URLSession
        let delegate: TransferDelegate
        let stopped: () -> Bool

        init(
            library: OfflineLibrary,
            job: OfflineLibrary.Job,
            policy: KikotoAssetRequestPolicy,
            serverUrl: String,
            session: URLSession,
            delegate: TransferDelegate,
            stopped: @escaping () -> Bool
        ) {
            self.library = library
            self.job = job
            self.policy = policy
            self.serverUrl = serverUrl
            self.session = session
            self.delegate = delegate
            self.stopped = stopped
        }

        func checkContinue() throws {
            if stopped() || !library.shouldContinue(job.code) {
                throw RunError.aborted
            }
        }

        func downloadFile(_ item: OfflineLibrary.JobItem) throws {
            guard let source = item.source else { throw RunError.fileFailure(OfflineError.invalidRequest) }
            let root = job.root
            let storedParent = OfflinePaths.parentOf(item.storedPath)
            let parent = storedParent.isEmpty ? job.code : "\(job.code)/\(storedParent)"
            let name = OfflinePaths.nameOf(item.storedPath)
            let partPath = try local(item.treePath) {
                try root.createFile(parent: parent, name: name + OfflinePaths.partSuffix)
            }
            var have = max(0, try local(item.treePath) { try root.length(partPath) })
            var expected = item.expectedSize
            let version = item.version
            // Only a part whose version the server can confirm resumes; any other starts over.
            if version == nil { have = 0 }

            for _ in 0..<OfflineDownloader.maxAttempts {
                try checkContinue()
                let resumeVersion = have > 0 ? version : nil
                let request = try buildRequest(route: source, rangeStart: have, version: resumeVersion)
                let outcome = try streamFileRequest(
                    request: request,
                    item: item,
                    partPath: partPath,
                    initialHave: have,
                    expected: expected,
                    version: resumeVersion
                )
                switch outcome {
                case let .completed(written):
                    try finishFile(item: item, partPath: partPath, parent: parent, name: name, size: written)
                    return
                case .retryFromZero:
                    have = 0
                    expected = nil
                    continue
                case let .alreadyComplete(size):
                    try finishFile(item: item, partPath: partPath, parent: parent, name: name, size: size)
                    return
                }
            }
            throw RunError.fileFailure(OfflineError.http)
        }

        private enum FileAttemptOutcome {
            case completed(Int64)
            case retryFromZero
            case alreadyComplete(Int64)
        }

        private func streamFileRequest(
            request: URLRequest,
            item: OfflineLibrary.JobItem,
            partPath: String,
            initialHave: Int64,
            expected: Int64?,
            version: String?
        ) throws -> FileAttemptOutcome {
            let semaphore = DispatchSemaphore(value: 0)
            var result: Result<FileAttemptOutcome, RunError> = .failure(.networkFailure)
            var writeHandle: OfflineWriteHandle?
            var written: Int64 = initialHave
            var expectedTotal: Int64 = -1

            let handler = TransferDelegate.RequestHandler(
                policy: policy,
                serverUrl: serverUrl,
                rangeStart: initialHave,
                version: version,
                onResponse: { [weak self] http in
                    guard let self else { return .cancel }
                    if self.stopped() || !self.library.shouldContinue(self.job.code) {
                        result = .failure(.aborted)
                        return .cancel
                    }
                    let status = http.statusCode
                    var startOffset = initialHave
                    var nextVersion = version
                    let total: Int64

                    if status == 206 && initialHave > 0 {
                        guard let range = OfflineDownloader.parseContentRange(http.value(forHTTPHeaderField: "Content-Range")),
                              range.start == initialHave
                        else {
                            result = .success(.retryFromZero)
                            return .cancel
                        }
                        total = range.total
                        // Another version or total means the file on the server changed: start again.
                        let answered = OfflinePaths.strongETag(http.value(forHTTPHeaderField: "ETag"))
                        if version == nil || answered != version || (total >= 0 && expected != nil && total != expected) {
                            result = .success(.retryFromZero)
                            return .cancel
                        }
                    } else if status == 200 || status == 206 {
                        startOffset = 0
                        nextVersion = OfflinePaths.strongETag(http.value(forHTTPHeaderField: "ETag"))
                        if status == 206 {
                            guard let range = OfflineDownloader.parseContentRange(http.value(forHTTPHeaderField: "Content-Range")),
                                  range.start == 0
                            else {
                                result = .failure(.fileFailure(OfflineError.http))
                                return .cancel
                            }
                            total = range.total
                        } else {
                            total = http.expectedContentLength
                        }
                        // The part is emptied before the new version is recorded: a stop in between
                        // must never leave the old bytes to be resumed as the new version.
                        do {
                            try self.job.root.withWriteFileHandle(partPath, offset: 0) { _ in }
                        } catch {
                            result = .failure(.localFailure(treePath: item.treePath))
                            return .cancel
                        }
                    } else if status == 416 && initialHave > 0 {
                        // The server answers 416 only when If-Range matched, so the part is that whole version.
                        let whole = OfflineDownloader.parseUnsatisfiedTotal(http.value(forHTTPHeaderField: "Content-Range"))
                        if whole == initialHave && (expected == nil || expected == initialHave) {
                            result = .success(.alreadyComplete(initialHave))
                        } else {
                            result = .success(.retryFromZero)
                        }
                        return .cancel
                    } else if status == 401 {
                        result = .failure(.workFailure(OfflineError.needsLogin))
                        return .cancel
                    } else {
                        result = .failure(.fileFailure(OfflineError.http))
                        return .cancel
                    }

                    expectedTotal = total
                    let nextExpected: Int64? = total >= 0 ? total : nil
                    self.library.recordRemoteFile(code: self.job.code, treePath: item.treePath, size: nextExpected, version: nextVersion)

                    if total >= 0 {
                        let remaining = total - startOffset
                        if let free = self.job.root.freeBytes(),
                           remaining > 0,
                           remaining + OfflineLibrary.spaceMarginBytes > free {
                            result = .failure(.workFailure(OfflineError.insufficientSpace))
                            return .cancel
                        }
                    }

                    do {
                        writeHandle = try self.job.root.openWriteHandle(partPath, offset: startOffset)
                        written = startOffset
                        return .allow
                    } catch {
                        result = .failure(.localFailure(treePath: item.treePath))
                        return .cancel
                    }
                },
                onData: { [weak self] data in
                    guard let self else { return false }
                    if self.stopped() || !self.library.shouldContinue(self.job.code) {
                        result = .failure(.aborted)
                        return false
                    }
                    guard let handle = writeHandle else {
                        result = .failure(.localFailure(treePath: item.treePath))
                        return false
                    }
                    do {
                        try handle.write(data)
                        written += Int64(data.count)
                        self.library.progress(code: self.job.code, treePath: item.treePath, partBytes: written)
                        return true
                    } catch {
                        self.library.progress(code: self.job.code, treePath: item.treePath, partBytes: written)
                        result = .failure(.localFailure(treePath: item.treePath))
                        return false
                    }
                },
                onComplete: { [weak self] error in
                    defer {
                        writeHandle?.close()
                        writeHandle = nil
                        semaphore.signal()
                    }
                    guard let self else { return }
                    if let handle = writeHandle {
                        do {
                            try handle.synchronize()
                        } catch {
                            result = .failure(.localFailure(treePath: item.treePath))
                            return
                        }
                    }
                    // If response/data handler already decided a terminal outcome or retry, keep it.
                    switch result {
                    case .success:
                        return
                    case .failure(.aborted), .failure(.fileFailure), .failure(.workFailure), .failure(.localFailure):
                        return
                    case .failure(.networkFailure):
                        break
                    }
                    if error != nil {
                        self.library.progress(code: self.job.code, treePath: item.treePath, partBytes: written)
                        if self.stopped() || !self.library.shouldContinue(self.job.code) {
                            result = .failure(.aborted)
                        } else {
                            result = .failure(.networkFailure)
                        }
                        return
                    }
                    if expectedTotal >= 0 && written != expectedTotal {
                        if written < expectedTotal {
                            self.library.progress(code: self.job.code, treePath: item.treePath, partBytes: written)
                            result = .failure(.networkFailure)
                        } else {
                            self.library.progress(code: self.job.code, treePath: item.treePath, partBytes: 0)
                            writeHandle?.close()
                            writeHandle = nil
                            _ = try? self.job.root.withWriteFileHandle(partPath, offset: 0) { _ in }
                            result = .failure(.fileFailure(OfflineError.sizeMismatch))
                        }
                        return
                    }
                    result = .success(.completed(written))
                }
            )

            let task = session.dataTask(with: request)
            delegate.register(handler, for: task.taskIdentifier)
            library.setActiveCancelHandler(code: job.code) {
                task.cancel()
            }
            defer { library.setActiveCancelHandler(code: job.code, handler: nil) }
            task.resume()
            semaphore.wait()

            switch result {
            case let .success(outcome): return outcome
            case let .failure(error): throw error
            }
        }

        private func finishFile(item: OfflineLibrary.JobItem, partPath: String, parent: String, name: String, size: Int64) throws {
            let storedPath = try local(item.treePath) {
                if let stale = try job.root.find(parent: parent, name: name) {
                    try job.root.delete(stale)
                }
                return try job.root.rename(path: partPath, newName: name)
            }
            library.completeFile(code: job.code, treePath: item.treePath, storedPath: storedPath, size: size)
        }

        func downloadParsedLyrics(_ item: OfflineLibrary.JobItem, route: String, parsedPath: String) throws {
            guard let (body, _) = try fetchSmall(route: route) else {
                library.completeParsedLyrics(code: job.code, treePath: item.treePath, storedPath: nil)
                return
            }
            let parent = "\(job.code)/\(OfflinePaths.parentOf(parsedPath))"
            let name = OfflinePaths.nameOf(parsedPath)
            let stored = try writeSmall(treePath: item.treePath, parent: parent, name: name, body: body)
            library.completeParsedLyrics(code: job.code, treePath: item.treePath, storedPath: stored)
        }

        func downloadCover(route: String) throws {
            guard let (body, contentType) = try fetchSmall(route: route) else {
                library.completeCover(code: job.code, storedPath: nil)
                return
            }
            let name = "cover.\(OfflinePaths.coverExtension(contentType: contentType, route: route))"
            let stored = try writeSmall(treePath: nil, parent: job.code, name: name, body: body)
            library.completeCover(code: job.code, storedPath: stored)
        }

        private func fetchSmall(route: String) throws -> (Data, String?)? {
            try checkContinue()
            let request = try buildRequest(route: route, rangeStart: 0, version: nil)
            let semaphore = DispatchSemaphore(value: 0)
            var result: Result<(Data, String?)?, RunError> = .failure(.networkFailure)
            var buffer = Data()
            var contentType: String?
            var decided = false

            let handler = TransferDelegate.RequestHandler(
                policy: policy,
                serverUrl: serverUrl,
                rangeStart: 0,
                version: nil,
                onResponse: { [weak self] http in
                    guard let self else { return .cancel }
                    if self.stopped() || !self.library.shouldContinue(self.job.code) {
                        result = .failure(.aborted)
                        decided = true
                        return .cancel
                    }
                    if http.statusCode == 401 {
                        result = .failure(.workFailure(OfflineError.needsLogin))
                        decided = true
                        return .cancel
                    }
                    if http.statusCode != 200 {
                        result = .success(nil)
                        decided = true
                        return .cancel
                    }
                    contentType = http.value(forHTTPHeaderField: "Content-Type")
                    return .allow
                },
                onData: { [weak self] data in
                    guard let self else { return false }
                    if self.stopped() || !self.library.shouldContinue(self.job.code) {
                        result = .failure(.aborted)
                        decided = true
                        return false
                    }
                    if buffer.count + data.count > OfflineDownloader.maxSmallBodyBytes {
                        result = .success(nil)
                        decided = true
                        return false
                    }
                    buffer.append(data)
                    return true
                },
                onComplete: { [weak self] error in
                    defer { semaphore.signal() }
                    guard let self, !decided else { return }
                    if error != nil {
                        if self.stopped() || !self.library.shouldContinue(self.job.code) {
                            result = .failure(.aborted)
                        } else {
                            result = .failure(.networkFailure)
                        }
                        return
                    }
                    result = .success((buffer, contentType))
                }
            )

            let task = session.dataTask(with: request)
            delegate.register(handler, for: task.taskIdentifier)
            library.setActiveCancelHandler(code: job.code) {
                task.cancel()
            }
            defer { library.setActiveCancelHandler(code: job.code, handler: nil) }
            task.resume()
            semaphore.wait()

            switch result {
            case let .success(value): return value
            case let .failure(error): throw error
            }
        }

        private func writeSmall(treePath: String?, parent: String, name: String, body: Data) throws -> String {
            if let free = job.root.freeBytes(),
               !body.isEmpty,
               Int64(body.count) + OfflineLibrary.spaceMarginBytes > free {
                throw RunError.workFailure(OfflineError.insufficientSpace)
            }
            return try local(treePath) {
                if let stalePart = try job.root.find(parent: parent, name: name + OfflinePaths.partSuffix) {
                    try job.root.delete(stalePart)
                }
                let part = try job.root.createFile(parent: parent, name: name + OfflinePaths.partSuffix)
                let handle = try job.root.openWriteHandle(part, offset: 0)
                do {
                    try handle.write(body)
                    try handle.synchronize()
                    handle.close()
                } catch {
                    handle.close()
                    throw error
                }
                if let stale = try job.root.find(parent: parent, name: name) {
                    try job.root.delete(stale)
                }
                return try job.root.rename(path: part, newName: name)
            }
        }

        /// A request for a route; a positive `rangeStart` asks for the rest of the
        /// file only while it is still `version`, else for the whole file.
        private func buildRequest(route: String, rangeStart: Int64, version: String?) throws -> URLRequest {
            guard let url = URL(string: OfflinePaths.serverURL(base: serverUrl, route: route)),
                  policy.allows(url, method: "GET"),
                  OfflineDownloader.isDownloadRoute(url, serverUrl: serverUrl)
            else {
                throw RunError.fileFailure(OfflineError.invalidRequest)
            }
            var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: OfflineDownloader.readTimeout)
            request.httpMethod = "GET"
            OfflineDownloader.applyHeaders(to: &request, policy: policy, rangeStart: rangeStart, version: version)
            return request
        }

        private func local<T>(_ treePath: String?, _ action: () throws -> T) throws -> T {
            do {
                return try action()
            } catch let err as RunError {
                throw err
            } catch {
                throw RunError.localFailure(treePath: treePath)
            }
        }
    }

    // MARK: URLSessionDataDelegate

    private final class TransferDelegate: NSObject, URLSessionDataDelegate {
        final class RequestHandler {
            let policy: KikotoAssetRequestPolicy
            let serverUrl: String
            let rangeStart: Int64
            let version: String?
            let onResponse: (HTTPURLResponse) -> URLSession.ResponseDisposition
            let onData: (Data) -> Bool
            let onComplete: (Error?) -> Void
            var redirects = 0

            init(
                policy: KikotoAssetRequestPolicy,
                serverUrl: String,
                rangeStart: Int64,
                version: String?,
                onResponse: @escaping (HTTPURLResponse) -> URLSession.ResponseDisposition,
                onData: @escaping (Data) -> Bool,
                onComplete: @escaping (Error?) -> Void
            ) {
                self.policy = policy
                self.serverUrl = serverUrl
                self.rangeStart = rangeStart
                self.version = version
                self.onResponse = onResponse
                self.onData = onData
                self.onComplete = onComplete
            }
        }

        private let lock = NSLock()
        private var handlers: [Int: RequestHandler] = [:]

        func register(_ handler: RequestHandler, for taskId: Int) {
            lock.lock()
            handlers[taskId] = handler
            lock.unlock()
        }

        private func handler(for taskId: Int) -> RequestHandler? {
            lock.lock()
            defer { lock.unlock() }
            return handlers[taskId]
        }

        private func removeHandler(for taskId: Int) -> RequestHandler? {
            lock.lock()
            defer { lock.unlock() }
            return handlers.removeValue(forKey: taskId)
        }

        func urlSession(
            _ session: URLSession,
            task: URLSessionTask,
            willPerformHTTPRedirection response: HTTPURLResponse,
            newRequest request: URLRequest,
            completionHandler: @escaping (URLRequest?) -> Void
        ) {
            guard let entry = handler(for: task.taskIdentifier),
                  entry.redirects < OfflineDownloader.maxRedirects,
                  let next = request.url,
                  entry.policy.allows(next, method: "GET"),
                  OfflineDownloader.isDownloadRoute(next, serverUrl: entry.serverUrl)
            else {
                // Declining passes the 3xx response to didReceive response, which rejects it.
                completionHandler(nil)
                return
            }
            entry.redirects += 1
            var redirected = request
            redirected.httpMethod = "GET"
            OfflineDownloader.applyHeaders(to: &redirected, policy: entry.policy, rangeStart: entry.rangeStart, version: entry.version)
            completionHandler(redirected)
        }

        func urlSession(
            _ session: URLSession,
            dataTask: URLSessionDataTask,
            didReceive response: URLResponse,
            completionHandler: @escaping (URLSession.ResponseDisposition) -> Void
        ) {
            guard let entry = handler(for: dataTask.taskIdentifier),
                  let http = response as? HTTPURLResponse
            else {
                completionHandler(.cancel)
                return
            }
            completionHandler(entry.onResponse(http))
        }

        func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
            guard let entry = handler(for: dataTask.taskIdentifier) else {
                dataTask.cancel()
                return
            }
            if !entry.onData(data) {
                dataTask.cancel()
            }
        }

        func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
            guard let entry = removeHandler(for: task.taskIdentifier) else { return }
            entry.onComplete(error)
        }
    }

    // MARK: Helpers

    static func applyHeaders(to request: inout URLRequest, policy: KikotoAssetRequestPolicy, rangeStart: Int64, version: String?) {
        request.setValue("identity", forHTTPHeaderField: "Accept-Encoding")
        request.setValue("1", forHTTPHeaderField: "X-Kikoto-Mobile")
        request.setValue(policy.authorizationHeader, forHTTPHeaderField: "Authorization")
        request.setValue(nil, forHTTPHeaderField: "Cookie")
        if rangeStart > 0, let version {
            request.setValue("bytes=\(rangeStart)-", forHTTPHeaderField: "Range")
            request.setValue(version, forHTTPHeaderField: "If-Range")
        } else {
            request.setValue(nil, forHTTPHeaderField: "Range")
            request.setValue(nil, forHTTPHeaderField: "If-Range")
        }
    }

    static func isDownloadRoute(_ url: URL, serverUrl: String) -> Bool {
        guard let baseComponents = URLComponents(string: serverUrl.trimmingCharacters(in: .whitespacesAndNewlines)),
              let urlComponents = URLComponents(url: url, resolvingAgainstBaseURL: false)
        else { return false }
        var basePath = baseComponents.percentEncodedPath
        while basePath.hasSuffix("/") { basePath.removeLast() }
        let rawPath = urlComponents.percentEncodedPath
        let routePath: String
        if basePath.isEmpty {
            routePath = rawPath
        } else {
            guard rawPath.hasPrefix(basePath + "/") else { return false }
            routePath = String(rawPath.dropFirst(basePath.count))
        }
        let route = routePath + (urlComponents.percentEncodedQuery.map { "?\($0)" } ?? "")
        return OfflinePaths.isDownloadSource(route) ||
            OfflinePaths.isLyricsSource(route) ||
            OfflinePaths.isCoverSource(route)
    }

    static func parseContentRange(_ value: String?) -> (start: Int64, end: Int64, total: Int64)? {
        guard let value else { return nil }
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        let nsRange = NSRange(trimmed.startIndex..., in: trimmed)
        guard let match = contentRangeRegex.firstMatch(in: trimmed, range: nsRange),
              let startR = Range(match.range(at: 1), in: trimmed),
              let endR = Range(match.range(at: 2), in: trimmed),
              let totalR = Range(match.range(at: 3), in: trimmed),
              let start = Int64(trimmed[startR]),
              let end = Int64(trimmed[endR])
        else { return nil }
        let totalStr = String(trimmed[totalR])
        let total: Int64
        if totalStr == "*" {
            total = -1
        } else if let parsed = Int64(totalStr) {
            total = parsed
        } else {
            return nil
        }
        if start > end || (total >= 0 && end >= total) { return nil }
        return (start, end, total)
    }

    static func parseUnsatisfiedTotal(_ value: String?) -> Int64 {
        guard let value else { return -1 }
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        let nsRange = NSRange(trimmed.startIndex..., in: trimmed)
        guard let match = unsatisfiedRangeRegex.firstMatch(in: trimmed, range: nsRange),
              let totalR = Range(match.range(at: 1), in: trimmed),
              let total = Int64(trimmed[totalR])
        else { return -1 }
        return total
    }
}
