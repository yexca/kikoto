import Foundation
import WebKit

/// Serves `kikoto-asset://asset/...` for media and image elements and remote
/// text fetches, which cannot send the session credential themselves. WKWebView
/// cannot intercept its own http(s) requests, so the frontend rewrites allowed
/// asset URLs to this scheme and this handler streams them from the configured
/// server with the bearer credential. Responses stream to WebKit; nothing is
/// buffered in memory.
final class KikotoAssetSchemeHandler: NSObject, WKURLSchemeHandler, URLSessionDataDelegate {
    static let scheme = "kikoto-asset"
    static let shared = KikotoAssetSchemeHandler()

    private static let readTimeout: TimeInterval = 30
    private static let hlsSegmentReadTimeout: TimeInterval = 120
    private static let maxRedirects = 3
    private static let blockedRequestHeaders: Set<String> = [
        "accept-encoding", "authorization", "connection", "content-length", "cookie", "host",
        "keep-alive", "proxy-authorization", "te", "trailer", "transfer-encoding", "upgrade",
        "x-kikoto-mobile",
    ]
    private static let blockedResponseHeaders: Set<String> = [
        "connection", "keep-alive", "proxy-authenticate", "set-cookie", "set-cookie2", "te",
        "trailer", "transfer-encoding", "upgrade",
    ]

    private final class Load {
        let schemeTask: WKURLSchemeTask
        let task: URLSessionDataTask
        let policy: KikotoAssetRequestPolicy
        let method: String
        let requestedRangeStart: Int64?
        var redirects = 0

        init(
            schemeTask: WKURLSchemeTask,
            task: URLSessionDataTask,
            policy: KikotoAssetRequestPolicy,
            method: String,
            requestedRangeStart: Int64?
        ) {
            self.schemeTask = schemeTask
            self.task = task
            self.policy = policy
            self.method = method
            self.requestedRangeStart = requestedRangeStart
        }
    }

    private let policyLock = NSLock()
    private var policy: KikotoAssetRequestPolicy?
    private let offlineServer = OfflineUrlServer()
    /// The app page origin, allowed to read responses through fetch and XHR.
    var appOrigin = ""

    // Loads are touched only on the main queue: WebKit calls start and stop on
    // main, and the session delivers its delegate callbacks there. A scheme task
    // must never be messaged after stop, so a stopped load is removed first.
    private var loads: [Int: Load] = [:]
    private lazy var session: URLSession = {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.httpCookieAcceptPolicy = .never
        configuration.httpShouldSetCookies = false
        configuration.httpCookieStorage = nil
        configuration.urlCache = nil
        configuration.requestCachePolicy = .reloadIgnoringLocalCacheData
        return URLSession(configuration: configuration, delegate: self, delegateQueue: .main)
    }()

    func configure(serverURL: String, credential: String) -> Bool {
        guard let next = KikotoAssetRequestPolicy(serverURL: serverURL, credential: credential) else { return false }
        policyLock.lock()
        policy = next
        policyLock.unlock()
        return true
    }

    func clear() {
        policyLock.lock()
        policy = nil
        policyLock.unlock()
    }

    private func currentPolicy() -> KikotoAssetRequestPolicy? {
        policyLock.lock()
        defer { policyLock.unlock() }
        return policy
    }

    // MARK: WKURLSchemeHandler

    func webView(_ webView: WKWebView, start urlSchemeTask: WKURLSchemeTask) {
        let request = urlSchemeTask.request
        if let url = request.url, OfflineUrlServer.isOfflineURL(url) {
            offlineServer.start(
                schemeTask: urlSchemeTask,
                library: KikotoOfflineStore.shared.library,
                appOrigin: appOrigin
            )
            return
        }
        let method = (request.httpMethod ?? "GET").uppercased()
        guard
            let policy = currentPolicy(),
            let url = request.url,
            let target = policy.target(forAssetURL: url, method: method)
        else {
            urlSchemeTask.didFailWithError(URLError(.resourceUnavailable))
            return
        }

        var upstream = URLRequest(
            url: target,
            cachePolicy: .reloadIgnoringLocalCacheData,
            timeoutInterval: policy.isHLSSegment(target) ? Self.hlsSegmentReadTimeout : Self.readTimeout
        )
        upstream.httpMethod = method
        for (name, value) in request.allHTTPHeaderFields ?? [:]
        where !Self.blockedRequestHeaders.contains(name.lowercased()) {
            upstream.setValue(value, forHTTPHeaderField: name)
        }
        Self.applyTransportHeaders(to: &upstream, policy: policy)

        let task = session.dataTask(with: upstream)
        loads[task.taskIdentifier] = Load(
            schemeTask: urlSchemeTask,
            task: task,
            policy: policy,
            method: method,
            requestedRangeStart: Self.requestedRangeStart(request.value(forHTTPHeaderField: "Range"))
        )
        task.resume()
    }

    func webView(_ webView: WKWebView, stop urlSchemeTask: WKURLSchemeTask) {
        offlineServer.stop(schemeTask: urlSchemeTask)
        guard let entry = loads.first(where: { $0.value.schemeTask === urlSchemeTask }) else { return }
        loads.removeValue(forKey: entry.key)
        entry.value.task.cancel()
    }

    // MARK: URLSessionDataDelegate

    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        guard
            let load = loads[task.taskIdentifier],
            load.redirects < Self.maxRedirects,
            let next = request.url,
            load.policy.allows(next, method: load.method)
        else {
            // Declining delivers the 3xx response, which is rejected below.
            completionHandler(nil)
            return
        }
        load.redirects += 1
        var redirected = request
        redirected.httpMethod = load.method
        Self.applyTransportHeaders(to: &redirected, policy: load.policy)
        completionHandler(redirected)
    }

    func urlSession(
        _ session: URLSession,
        dataTask: URLSessionDataTask,
        didReceive response: URLResponse,
        completionHandler: @escaping (URLSession.ResponseDisposition) -> Void
    ) {
        guard let load = loads[dataTask.taskIdentifier] else {
            completionHandler(.cancel)
            return
        }
        guard
            let http = response as? HTTPURLResponse,
            !(300...399).contains(http.statusCode),
            Self.rangeMatches(http, requestedStart: load.requestedRangeStart),
            let url = load.schemeTask.request.url,
            let forwarded = HTTPURLResponse(
                url: url,
                statusCode: http.statusCode,
                httpVersion: "HTTP/1.1",
                headerFields: responseHeaders(http)
            )
        else {
            fail(dataTask.taskIdentifier)
            completionHandler(.cancel)
            return
        }
        load.schemeTask.didReceive(forwarded)
        completionHandler(.allow)
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        loads[dataTask.taskIdentifier]?.schemeTask.didReceive(data)
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        guard let load = loads.removeValue(forKey: task.taskIdentifier) else { return }
        if error != nil {
            // Upstream details stay out of the page.
            load.schemeTask.didFailWithError(URLError(.networkConnectionLost))
        } else {
            load.schemeTask.didFinish()
        }
    }

    // MARK: Helpers

    private func fail(_ taskIdentifier: Int) {
        loads.removeValue(forKey: taskIdentifier)?.schemeTask.didFailWithError(URLError(.badServerResponse))
    }

    private func responseHeaders(_ response: HTTPURLResponse) -> [String: String] {
        var headers: [String: String] = [:]
        for (key, value) in response.allHeaderFields {
            guard let name = key as? String, let text = value as? String else { continue }
            if Self.blockedResponseHeaders.contains(name.lowercased()) { continue }
            headers[name] = text
        }
        // The page origin differs from this scheme, so fetch and XHR reads of
        // lyrics, text previews, and HLS playlists need an explicit grant.
        if !appOrigin.isEmpty, !headers.keys.contains(where: { $0.lowercased() == "access-control-allow-origin" }) {
            headers["Access-Control-Allow-Origin"] = appOrigin
        }
        return headers
    }

    private static func applyTransportHeaders(to request: inout URLRequest, policy: KikotoAssetRequestPolicy) {
        // Media ranges must describe the bytes exposed by the response stream.
        // Do not let transparent HTTP compression change that byte coordinate.
        request.setValue("identity", forHTTPHeaderField: "Accept-Encoding")
        request.setValue("1", forHTTPHeaderField: "X-Kikoto-Mobile")
        request.setValue(policy.authorizationHeader, forHTTPHeaderField: "Authorization")
        request.setValue(nil, forHTTPHeaderField: "Cookie")
    }

    private static func requestedRangeStart(_ value: String?) -> Int64? {
        guard let value, let match = value.range(of: "^bytes\\s*=\\s*(\\d+)-", options: [.regularExpression, .caseInsensitive])
        else { return nil }
        let digits = value[match].filter(\.isNumber)
        return Int64(digits)
    }

    private static func rangeMatches(_ response: HTTPURLResponse, requestedStart: Int64?) -> Bool {
        guard response.statusCode == 206 else { return true }
        guard
            let contentRange = response.value(forHTTPHeaderField: "Content-Range"),
            let match = contentRange.range(of: "^bytes\\s+(\\d+)\\s*-", options: [.regularExpression, .caseInsensitive]),
            let start = Int64(contentRange[match].filter(\.isNumber))
        else { return false }
        return requestedStart == nil || requestedStart == start
    }
}
