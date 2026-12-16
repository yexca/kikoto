import Foundation
import Network
import UIKit

/// The process-wide iOS offline store: `OfflineLibrary`, local & security-scoped
/// storage roots, Keychain/UserDefaults credential lookup, network monitoring,
/// and ephemeral-session download / move workers with finite background tasks.
final class KikotoOfflineStore: OfflineLibraryHost {
    static let shared = KikotoOfflineStore()

    /// Capacitor Preferences default prefix + server URL key written by the frontend.
    private static let serverPreferenceKey = "CapacitorStorage.kikoto:mobile-server-url"
    private static let worksFolderName = "Kikoto"
    private static let metadataFolderName = "offline"

    private let appSupportDir: URL
    private let privateStorageRoot: LocalFileOfflineRoot
    let bookmarks: OfflineBookmarkStore
    private(set) var library: OfflineLibrary!
    private var downloader: OfflineDownloader!
    private var mover: OfflineMover!

    private let treesLock = NSLock()
    private var treeRoots: [String: SecurityScopedFolderRoot] = [:]

    private let listenerLock = NSLock()
    private var listener: ((String, [String: Any]) -> Void)?

    // Network status tracked by NWPathMonitor.
    private let networkMonitor = NWPathMonitor()
    private let networkQueue = DispatchQueue(label: "com.yexca.kikoto.offline.network")
    private let networkLock = NSLock()
    private var hasPathUpdate = false
    private var networkSatisfied = true
    private var networkExpensive = false
    private var networkCellular = false

    // Serial execution and scheduling for downloads and moves.
    private let downloadQueue = DispatchQueue(label: "com.yexca.kikoto.offline.download", qos: .utility)
    private let moveQueue = DispatchQueue(label: "com.yexca.kikoto.offline.move", qos: .utility)
    private let scheduleLock = NSLock()
    private var downloadRunning = false
    private var downloadPending = false
    private var pendingWifiOnly = true
    private var retryWorkItem: DispatchWorkItem?
    private var retryDelaySeconds: TimeInterval = 3
    private var moveRunning = false
    private var movePending = false

    private init() {
        let fm = FileManager.default
        let support = fm.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? fm.temporaryDirectory
        if !fm.fileExists(atPath: support.path) {
            try? fm.createDirectory(at: support, withIntermediateDirectories: true)
        }
        self.appSupportDir = support

        let worksDir = support.appendingPathComponent(Self.worksFolderName, isDirectory: true)
        let metadataDir = support.appendingPathComponent(Self.metadataFolderName, isDirectory: true)
        if !fm.fileExists(atPath: metadataDir.path) {
            try? fm.createDirectory(at: metadataDir, withIntermediateDirectories: true)
        }
        OfflineMetadataFiles.excludeFromBackup(worksDir)
        OfflineMetadataFiles.excludeFromBackup(metadataDir)

        self.privateStorageRoot = LocalFileOfflineRoot(baseURL: worksDir)
        self.bookmarks = OfflineBookmarkStore(directory: metadataDir)
        self.library = OfflineLibrary(directory: metadataDir, host: self)
        self.downloader = OfflineDownloader(library: library)
        self.mover = OfflineMover(library: library)

        startNetworkMonitor()
    }

    func setListener(_ next: ((String, [String: Any]) -> Void)?) {
        listenerLock.lock()
        listener = next
        listenerLock.unlock()
    }

    /// Resumes any queued downloads or moves (called at startup and when returning to foreground).
    func resumePendingWork() {
        downloadQueue.async { [weak self] in
            guard let self else { return }
            self.scheduleLock.lock()
            self.retryWorkItem?.cancel()
            self.retryWorkItem = nil
            self.retryDelaySeconds = 3
            self.scheduleLock.unlock()

            if self.library.hasRunnableMove() {
                self.scheduleMove()
            }
            if self.library.hasRunnableJob() {
                self.schedule(wifiOnly: self.library.wifiOnlyEnabled(), replace: false)
            }
        }
    }

    // MARK: OfflineLibraryHost

    func privateRoot() -> OfflineRoot {
        privateStorageRoot
    }

    func treeRoot(uri: String) -> OfflineRoot {
        treesLock.lock()
        defer { treesLock.unlock() }
        if let existing = treeRoots[uri] { return existing }
        let root = SecurityScopedFolderRoot(uri: uri, bookmarks: bookmarks)
        treeRoots[uri] = root
        return root
    }

    func treePermitted(uri: String) -> Bool {
        bookmarks.contains(uri: uri)
    }

    func grantedTrees() -> [(uri: String, label: String)] {
        bookmarks.grantedTrees()
    }

    func releaseTree(uri: String) {
        bookmarks.release(uri: uri)
        treesLock.lock()
        treeRoots.removeValue(forKey: uri)
        treesLock.unlock()
    }

    func credentials() -> (serverUrl: String, token: String)? {
        guard let rawServer = UserDefaults.standard.string(forKey: Self.serverPreferenceKey) else { return nil }
        let serverUrl = rawServer.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !serverUrl.isEmpty,
              let rawToken = KikotoSessionCredentialPlugin.readStoredSessionToken()
        else { return nil }
        let token = rawToken.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !token.isEmpty else { return nil }
        return (serverUrl, token)
    }

    func networkReady(wifiOnly: Bool) -> Bool {
        networkLock.lock()
        let satisfied = networkSatisfied
        let expensive = networkExpensive
        let cellular = networkCellular
        networkLock.unlock()
        guard satisfied else { return false }
        return !wifiOnly || (!expensive && !cellular)
    }

    func schedule(wifiOnly: Bool, replace: Bool) {
        scheduleLock.lock()
        retryWorkItem?.cancel()
        retryWorkItem = nil
        pendingWifiOnly = wifiOnly
        if replace {
            retryDelaySeconds = 3
        }
        let shouldStart: Bool
        if downloadRunning {
            downloadPending = true
            shouldStart = false
        } else {
            downloadRunning = true
            downloadPending = false
            shouldStart = true
        }
        scheduleLock.unlock()

        if replace {
            library.abortActive()
        }
        if shouldStart {
            startDownloadPass()
        }
    }

    func scheduleMove() {
        scheduleLock.lock()
        let shouldStart: Bool
        if moveRunning {
            movePending = true
            shouldStart = false
        } else {
            moveRunning = true
            movePending = false
            shouldStart = true
        }
        scheduleLock.unlock()

        if shouldStart {
            startMovePass()
        }
    }

    func emit(event: String, data: [String: Any]) {
        listenerLock.lock()
        let current = listener
        listenerLock.unlock()
        current?(event, data)
    }

    // MARK: Workers

    private func startDownloadPass() {
        downloadQueue.async { [weak self] in
            guard let self else { return }
            while true {
                self.scheduleLock.lock()
                let wifiOnly = self.pendingWifiOnly
                self.downloadPending = false
                self.scheduleLock.unlock()

                if !self.networkReady(wifiOnly: wifiOnly) {
                    self.scheduleLock.lock()
                    self.downloadRunning = false
                    self.scheduleLock.unlock()
                    return
                }

                let stopFlag = StopFlag()
                let bgTask = BackgroundTaskGuard(name: "com.yexca.kikoto.offline.download") { [weak self] in
                    stopFlag.stop()
                    self?.library.abortActive()
                }
                let outcome = self.downloader.run(wifiOnly: wifiOnly) { stopFlag.isStopped }
                bgTask.end()

                self.scheduleLock.lock()
                if outcome == .retry && !stopFlag.isStopped {
                    let delay = self.retryDelaySeconds
                    self.retryDelaySeconds = min(self.retryDelaySeconds * 2, 30)
                    let item = DispatchWorkItem { [weak self] in
                        guard let self else { return }
                        if self.library.hasRunnableJob() {
                            self.schedule(wifiOnly: self.library.wifiOnlyEnabled(), replace: false)
                        }
                    }
                    self.retryWorkItem = item
                    self.downloadRunning = false
                    self.scheduleLock.unlock()
                    self.downloadQueue.asyncAfter(deadline: .now() + delay, execute: item)
                    return
                }

                if outcome == .idle {
                    self.retryDelaySeconds = 3
                }

                if self.downloadPending && !stopFlag.isStopped {
                    self.scheduleLock.unlock()
                    continue
                }
                self.downloadRunning = false
                self.scheduleLock.unlock()
                return
            }
        }
    }

    private func startMovePass() {
        moveQueue.async { [weak self] in
            guard let self else { return }
            while true {
                self.scheduleLock.lock()
                self.movePending = false
                self.scheduleLock.unlock()

                let stopFlag = StopFlag()
                let bgTask = BackgroundTaskGuard(name: "com.yexca.kikoto.offline.move") { [weak self] in
                    stopFlag.stop()
                    self?.library.stopActiveMove()
                }
                _ = self.mover.run { stopFlag.isStopped }
                bgTask.end()

                self.scheduleLock.lock()
                if self.movePending && !stopFlag.isStopped {
                    self.scheduleLock.unlock()
                    continue
                }
                self.moveRunning = false
                self.scheduleLock.unlock()
                return
            }
        }
    }

    // MARK: Network Monitoring

    private func startNetworkMonitor() {
        networkMonitor.pathUpdateHandler = { [weak self] path in
            guard let self else { return }
            let satisfied = path.status == .satisfied
            let expensive = path.isExpensive
            let cellular = path.usesInterfaceType(.cellular)

            self.networkLock.lock()
            let changed = !self.hasPathUpdate ||
                self.networkSatisfied != satisfied ||
                self.networkExpensive != expensive ||
                self.networkCellular != cellular
            self.hasPathUpdate = true
            self.networkSatisfied = satisfied
            self.networkExpensive = expensive
            self.networkCellular = cellular
            self.networkLock.unlock()

            if changed {
                let wifiOnly = self.library.wifiOnlyEnabled()
                if !self.networkReady(wifiOnly: wifiOnly) {
                    // Cut an active transfer if Wi-Fi drops while Wi-Fi-only is on.
                    self.library.abortActive()
                } else {
                    self.scheduleLock.lock()
                    self.retryDelaySeconds = 3
                    self.scheduleLock.unlock()
                }
                self.library.onNetworkChanged()
            }
        }
        networkMonitor.start(queue: networkQueue)
    }
}

private final class StopFlag {
    private let lock = NSLock()
    private var stopped = false

    var isStopped: Bool {
        lock.lock()
        defer { lock.unlock() }
        return stopped
    }

    func stop() {
        lock.lock()
        stopped = true
        lock.unlock()
    }
}

/// Wraps `UIApplication.beginBackgroundTask` so the identifier is ended exactly once.
private final class BackgroundTaskGuard {
    private let lock = NSLock()
    private var identifier: UIBackgroundTaskIdentifier = .invalid

    init(name: String, onExpire: @escaping () -> Void) {
        let taskId = UIApplication.shared.beginBackgroundTask(withName: name) { [weak self] in
            onExpire()
            self?.end()
        }
        lock.lock()
        identifier = taskId
        lock.unlock()
    }

    func end() {
        lock.lock()
        let taskId = identifier
        identifier = .invalid
        lock.unlock()
        if taskId != .invalid {
            UIApplication.shared.endBackgroundTask(taskId)
        }
    }

    deinit {
        end()
    }
}
