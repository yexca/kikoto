import Foundation

/// Host dependencies supplied by `KikotoOfflineStore` to `OfflineLibrary`.
protocol OfflineLibraryHost: AnyObject {
    func privateRoot() -> OfflineRoot
    func treeRoot(uri: String) -> OfflineRoot
    func treePermitted(uri: String) -> Bool
    func grantedTrees() -> [(uri: String, label: String)]
    func releaseTree(uri: String)
    func credentials() -> (serverUrl: String, token: String)?
    func networkReady(wifiOnly: Bool) -> Bool
    func schedule(wifiOnly: Bool, replace: Bool)
    func scheduleMove()
    func emit(event: String, data: [String: Any])
}

/// Downloaded works on this device: locations, manifests, private records, the
/// download queue, moves, and playback lookups. Thread-safe via `NSRecursiveLock`.
final class OfflineLibrary {
    static let stateQueued = "queued"
    static let stateDownloading = "downloading"
    static let statePaused = "paused"
    static let stateWaitingNetwork = "waiting-network"
    static let stateNeedsLogin = "needs-login"
    static let stateComplete = "complete"
    static let stateFailed = "failed"
    static let stateLocationUnavailable = "location-unavailable"
    static let stateOfflineMode = "offline-mode"

    static let moveQueued = "queued"
    static let moveMoving = "moving"
    static let moveFailed = "failed"

    static let eventProgress = "progress"
    static let eventLocationUnavailable = "locationUnavailable"

    static let spaceMarginBytes: Int64 = 16 * 1024 * 1024
    private static let moveMetadataBytes: Int64 = 1024 * 1024
    private static let availabilityTTL: TimeInterval = 2.0
    private static let progressInterval: TimeInterval = 0.5

    private static let indexFile = "index.json"
    private static let settingsFile = "settings.json"
    private static let movesFile = "moves.json"
    private static let worksDir = "works"

    struct Served {
        let root: OfflineRoot
        let path: String
        let name: String
    }

    struct JobItem {
        let treePath: String
        let storedPath: String
        let complete: Bool
        let source: String?
        let expectedSize: Int64?
        let version: String?
        let parsedSource: String?
        let parsedPath: String?
    }

    struct Job {
        let code: String
        let root: OfflineRoot
        let coverSource: String?
        let items: [JobItem]
    }

    struct MoveJob {
        let code: String
        let source: OfflineRoot
        let target: OfflineRoot
        let manifest: OfflineManifest
        let resumed: Bool
    }

    private final class Transfer {
        let code: String
        var treePath: String?
        var aborted: Bool = false
        private let cancelLock = NSLock()
        private var cancelHandler: (() -> Void)?

        init(code: String) {
            self.code = code
        }

        func setCancelHandler(_ handler: (() -> Void)?) {
            cancelLock.lock()
            let wasAborted = aborted
            cancelHandler = handler
            cancelLock.unlock()
            if wasAborted { handler?() }
        }

        func abort() {
            cancelLock.lock()
            aborted = true
            let handler = cancelHandler
            cancelLock.unlock()
            handler?()
        }
    }

    private final class ActiveMove {
        let code: String
        var cancelled: Bool = false
        var stopped: Bool = false

        init(code: String) {
            self.code = code
        }
    }

    private struct FileRequest {
        var treePath: String
        var kind: String
        var size: Int64?
        var source: String
        var parsedLyrics: String?
        var lyrics: [String]?
    }

    private let directory: URL
    private let host: OfflineLibraryHost
    private let lock = NSRecursiveLock()

    private var loaded = false
    private var index = OfflineIndex()
    private var currentLocation: String?
    private var hideFromMedia = true
    private var wifiOnly = true
    private var manualOffline = false
    private var readLocal = true
    private var moves = OfflineMoves()
    private var activeMove: ActiveMove?
    private var owner: OfflineRecord.Owner?
    private var records: [String: OfflineRecord] = [:]
    private var manifests: [String: OfflineManifest] = [:]
    private var availability: [String: Bool] = [:]
    private var availabilityCheckedAt: [String: TimeInterval] = [:]
    private var waitingNetwork: Set<String> = []
    private var lastProgressAt: [String: TimeInterval] = [:]
    private var queueSequence: Int64 = 0
    private var active: Transfer?

    init(directory: URL, host: OfflineLibraryHost) {
        self.directory = directory
        self.host = host
    }

    private func synchronized<T>(_ body: () throws -> T) rethrows -> T {
        lock.lock()
        defer { lock.unlock() }
        return try body()
    }

    // MARK: Locations and Options

    func locations() -> [String: Any] {
        synchronized {
            load()
            availabilityCheckedAt.removeAll()
            let current = currentLocation.flatMap { index.location($0) }
            let currentAvailable = current.map { available($0.id) } ?? false
            var trees: [[String: Any]] = []
            for location in index.locations {
                guard location.isTree, let uri = location.uri, host.treePermitted(uri: uri) else { continue }
                guard locationInUse(location.id) else { continue }
                trees.append(location.toContract())
            }
            let root = current.flatMap { rootFor($0.id) }
            let free: Any = (root != nil && currentAvailable) ? (root!.freeBytes().map { NSNumber(value: $0) } ?? NSNull()) : NSNull()
            return [
                "current": current?.toContract() ?? NSNull(),
                "currentAvailable": currentAvailable,
                "sdcardAvailable": false,
                "hideFromMediaSupported": false,
                "trees": trees,
                "free": free,
            ]
        }
    }

    func addTree(uri: String, label: String) -> [String: Any] {
        synchronized {
            load()
            let location: OfflineIndex.Location
            if let existing = index.treeByUri(uri) {
                location = existing
                if !label.isEmpty { location.label = label }
            } else {
                location = OfflineIndex.Location(id: index.nextTreeId(), uri: uri, label: label)
                index.locations.append(location)
            }
            availabilityCheckedAt.removeValue(forKey: location.id)
            scan(location.id)
            saveIndex()
            return location.toContract()
        }
    }

    func setLocation(_ requested: [String: Any]) throws {
        try synchronized {
            load()
            let nextId = try resolveLocation(requested)
            let previous = currentLocation
            currentLocation = nextId
            saveSettings()
            if let previous { releaseUnusedTree(previous) }
            saveIndex()
        }
    }

    private func resolveLocation(_ requested: [String: Any]) throws -> String {
        let kind = OfflineJson.string(requested, "kind")
        if kind == OfflineIndex.privateId {
            return OfflineIndex.privateId
        }
        if kind == "sdcard" {
            throw OfflineError(OfflineError.locationUnavailable, "SD card storage is not available on this device.")
        }
        if kind == "tree" {
            guard let uri = OfflineJson.string(requested, "uri"), !uri.isEmpty else {
                throw OfflineError(OfflineError.invalidRequest, "A folder location needs its URI.")
            }
            guard host.treePermitted(uri: uri) else {
                throw OfflineError(OfflineError.locationUnavailable, "The folder is no longer granted.")
            }
            if let existing = index.treeByUri(uri) {
                return existing.id
            }
            let location = OfflineIndex.Location(
                id: index.nextTreeId(),
                uri: uri,
                label: OfflineJson.string(requested, "label", default: "")
            )
            index.locations.append(location)
            return location.id
        }
        throw OfflineError(OfflineError.invalidRequest, "Unknown location kind.")
    }

    func options() -> [String: Any] {
        synchronized {
            load()
            return [
                "hideFromMedia": hideFromMedia,
                "wifiOnly": wifiOnly,
                "manualOffline": manualOffline,
                "readLocal": readLocal,
            ]
        }
    }

    func setOptions(hideFromMedia nextHide: Bool?, wifiOnly nextWifi: Bool?, manualOffline nextOffline: Bool?, readLocal nextReadLocal: Bool?) {
        synchronized {
            load()
            let wifiChanged = nextWifi != nil && wifiOnly != nextWifi!
            let offlineChanged = nextOffline != nil && manualOffline != nextOffline!
            if let nextHide { hideFromMedia = nextHide }
            if let nextWifi { wifiOnly = nextWifi }
            if let nextOffline { manualOffline = nextOffline }
            if let nextReadLocal { readLocal = nextReadLocal }
            saveSettings()
            if offlineChanged && manualOffline {
                active?.abort()
            }
            if wifiChanged || offlineChanged {
                waitingNetwork.removeAll()
                if hasRunnableJob() { host.schedule(wifiOnly: wifiOnly, replace: wifiChanged) }
                emitAllIncomplete()
            }
        }
    }

    func manualOfflineEnabled() -> Bool {
        synchronized {
            load()
            return manualOffline
        }
    }

    func wifiOnlyEnabled() -> Bool {
        synchronized {
            load()
            return wifiOnly
        }
    }

    func setOwner(_ next: OfflineRecord.Owner?) {
        synchronized {
            load()
            let changed = next != owner
            owner = next
            if changed {
                saveSettings()
                if let active {
                    let rec = record(active.code)
                    if rec == nil || !ownerMatches(rec?.owner) {
                        active.abort()
                    }
                }
            }
            var cleared = false
            for rec in allRecords() {
                if rec.error == OfflineError.needsLogin, let next, next == rec.owner {
                    rec.error = nil
                    saveRecord(rec)
                    cleared = true
                }
            }
            if !changed && !cleared { return }
            if hasRunnableJob() { host.schedule(wifiOnly: wifiOnly, replace: false) }
            emitAllIncomplete()
        }
    }

    func onNetworkChanged() {
        synchronized {
            load()
            waitingNetwork.removeAll()
            if hasRunnableJob() && host.networkReady(wifiOnly: wifiOnly) {
                host.schedule(wifiOnly: wifiOnly, replace: false)
            }
            emitAllIncomplete()
        }
    }

    // MARK: Queue

    func enqueue(_ request: [String: Any]) throws {
        try synchronized {
            load()
            guard let code = OfflineJson.string(request, "primaryCode"), OfflinePaths.isWorkCode(code) else {
                throw OfflineError(OfflineError.invalidRequest, "Invalid primary code.")
            }
            let workInfo = try normalizeWorkInfo(OfflineJson.object(request, "work"))
            let mapping = try normalizeMapping(OfflineJson.object(request, "mapping"))
            let files = try parseFiles(OfflineJson.array(request, "files"))
            var cover: String?
            if let rawCover = request["cover"], !(rawCover is NSNull) {
                guard let coverStr = rawCover as? String, OfflinePaths.isCoverSource(coverStr) else {
                    throw OfflineError(OfflineError.invalidRequest, "Invalid cover route.")
                }
                cover = coverStr
            }
            let detail: Any? = (request["detail"] == nil || request["detail"] is NSNull)
                ? nil
                : OfflineJson.deepCopy(request["detail"]!)

            let mappingServer = OfflineJson.string(mapping, "serverUrl", default: "")
            guard let owner, owner.serverUrl == OfflineRecord.normalizeServer(mappingServer) else {
                throw OfflineError(OfflineError.needsLogin, "Sign in to this server to download.")
            }

            let existing = index.works[code]
            let locationId: String
            if let existing {
                if movePending(code) {
                    throw OfflineError(OfflineError.busy, "The work is being moved.")
                }
                locationId = existing.location
                if !available(locationId) {
                    throw OfflineError(OfflineError.locationUnavailable, "The download location is unavailable.")
                }
            } else {
                guard let current = currentLocation, index.location(current) != nil, available(current) else {
                    throw OfflineError(OfflineError.locationRequired, "Choose where downloads go.")
                }
                locationId = current
            }

            guard let root = rootFor(locationId) else {
                throw OfflineError(OfflineError.locationUnavailable, "The download location is unavailable.")
            }
            if existing == nil {
                settleRemovals(locationId)
                if index.removalPending(locationId, code) {
                    throw OfflineError(OfflineError.io, "The work's earlier copy could not be deleted yet.")
                }
            }
            var manifest = existing == nil ? readManifestFrom(root: root, code: code) : self.manifest(code)
            if manifest == nil && existing != nil {
                throw OfflineError(OfflineError.locationUnavailable, "The work's manifest cannot be read.")
            }
            if manifest == nil, try targetHolds(locationId: locationId, code: code) {
                // A folder without the work's manifest is not the app's: downloading into it could replace the user's files.
                throw OfflineError(OfflineError.targetExists, "The location already has a folder for this work.")
            }
            let rec = record(code) ?? OfflineRecord(primaryCode: code)
            // What another account queued names files by that server's ids, which mean other files here.
            let rebinding = rec.owner != owner
            let sameServer = rec.owner?.serverUrl == owner.serverUrl
            let requested = Set(files.map { $0.treePath })

            var needed: Int64 = 0
            // Partial downloads that came from another server or another file start over.
            var restarted = Set<String>()
            var staleParts: [String] = []
            for file in files {
                let entry = manifest?.file(file.treePath)
                if let entry, entry.isComplete { continue }
                let job = rec.files[file.treePath]
                let keepsPart = job != nil && sameServer && job?.source == file.source
                if let entry, !keepsPart {
                    restarted.insert(file.treePath)
                    staleParts.append(entry.storedPath)
                }
                let size = file.size ?? 0
                needed += max(0, size - (keepsPart ? (job?.partBytes ?? 0) : 0))
            }
            // A file queued for the earlier owner that this request does not name is dropped.
            var dropped = Set<String>()
            if rebinding, let manifest {
                for entry in manifest.files where !entry.isComplete && !requested.contains(entry.treePath) {
                    dropped.insert(entry.treePath)
                    staleParts.append(entry.storedPath)
                }
            }
            if let free = root.freeBytes(), needed > 0, needed + Self.spaceMarginBytes > free {
                throw OfflineError(OfflineError.insufficientSpace, "Not enough free space for this download.")
            }
            if !staleParts.isEmpty {
                if active?.code == code { active?.abort() }
                do {
                    for storedPath in staleParts {
                        let path = code + "/" + storedPath + OfflinePaths.partSuffix
                        if try root.find(parent: OfflinePaths.parentOf(path), name: OfflinePaths.nameOf(path)) != nil {
                            try root.delete(path)
                        }
                    }
                } catch {
                    markUnavailableIfGone(locationId)
                    throw OfflineError(
                        available(locationId) ? OfflineError.io : OfflineError.locationUnavailable,
                        "Could not discard a partial download."
                    )
                }
            }

            let targetManifest = manifest ?? OfflineManifest(primaryCode: code, downloadedAt: OfflineJson.isoTimestamp(), work: workInfo)
            targetManifest.work = workInfo
            manifest = targetManifest
            if !dropped.isEmpty {
                targetManifest.files.removeAll { dropped.contains($0.treePath) }
                for treePath in dropped { rec.files.removeValue(forKey: treePath) }
            }
            if rebinding {
                // Lyrics and covers still to fetch were routes on the earlier server; this request names them again.
                for job in rec.files.values where !job.parsedDone { job.parsedSource = nil }
                if !rec.coverDone { rec.coverSource = nil }
            }

            for file in files {
                let entry: OfflineManifest.FileEntry
                if let existingEntry = targetManifest.file(file.treePath) {
                    entry = existingEntry
                    if !entry.isComplete {
                        entry.state = OfflineManifest.statePending
                        if let size = file.size { entry.size = size }
                    }
                } else {
                    let stored = OfflinePaths.storedPath(treePath: file.treePath, usedStoredPaths: targetManifest.storedPaths())
                    entry = OfflineManifest.FileEntry(treePath: file.treePath, storedPath: stored, kind: file.kind)
                    entry.size = file.size
                    targetManifest.files.append(entry)
                }
                if let lyrics = file.lyrics { entry.lyrics = lyrics }

                let job = rec.files[file.treePath] ?? OfflineRecord.JobFile()
                rec.files[file.treePath] = job
                if !entry.isComplete {
                    job.source = file.source
                    job.error = nil
                    if restarted.contains(file.treePath) {
                        job.partBytes = 0
                        job.expectedSize = nil
                        job.version = nil
                    }
                }
                if let parsedLyrics = file.parsedLyrics, (entry.parsedLyrics == nil || !job.parsedDone) {
                    job.parsedSource = parsedLyrics
                    job.parsedDone = false
                }
            }

            let treePaths = Set(targetManifest.files.map { $0.treePath })
            for entry in targetManifest.files {
                guard let lyrics = entry.lyrics else { continue }
                var kept: [String] = []
                for path in lyrics where treePaths.contains(path) && !kept.contains(path) {
                    kept.append(path)
                }
                entry.lyrics = kept
            }

            if let cover, targetManifest.cover == nil {
                rec.coverSource = cover
                rec.coverDone = false
            }
            rec.owner = owner
            rec.detail = detail
            var server = mapping
            server["checkedAt"] = OfflineJson.isoTimestamp()
            rec.servers[OfflineRecord.normalizeServer(mappingServer)] = server
            rec.paused = false
            rec.error = nil
            rec.queuedAt = nextQueueSequence()

            do {
                try writeManifest(root: root, manifest: targetManifest)
            } catch {
                markUnavailableIfGone(locationId)
                throw OfflineError(
                    available(locationId) ? OfflineError.io : OfflineError.locationUnavailable,
                    "Could not write the work's manifest."
                )
            }
            manifests[code] = targetManifest
            records[code] = rec
            saveRecord(rec)
            if existing == nil { index.works[code] = OfflineIndex.Work(location: locationId) }
            refreshIndexWork(code)
            saveIndex()
            if !manualOffline { host.schedule(wifiOnly: wifiOnly, replace: false) }
            emitProgress(code, force: true)
        }
    }

    func pause(_ code: String) throws {
        try synchronized {
            let rec = try requireRecord(code)
            rec.paused = true
            saveRecord(rec)
            if active?.code == code { active?.abort() }
            refreshAndEmit(code)
        }
    }

    func resume(_ code: String) throws {
        try synchronized {
            let rec = try requireRecord(code)
            rec.paused = false
            rec.error = nil
            waitingNetwork.remove(code)
            if let manifest = manifest(code) {
                var changed = false
                for entry in manifest.files {
                    if entry.state == OfflineManifest.stateFailed,
                       let job = rec.files[entry.treePath], job.source != nil {
                        entry.state = OfflineManifest.statePending
                        job.error = nil
                        changed = true
                    }
                }
                if changed { saveManifestQuietly(code, manifest: manifest) }
            }
            saveRecord(rec)
            if hasRunnableJob() { host.schedule(wifiOnly: wifiOnly, replace: false) }
            refreshAndEmit(code)
        }
    }

    func remove(_ code: String) throws {
        try synchronized {
            load()
            guard let work = index.works[code] else {
                throw OfflineError(OfflineError.invalidRequest, "Unknown work.")
            }
            let move = moves.moves[code]
            if let move, move.phase == OfflineMoves.copying || move.phase == OfflineMoves.cancelling {
                throw OfflineError(OfflineError.busy, "Cancel the move first.")
            }
            if let move {
                // Keep the journal and folder grant until the move's own leftover is gone.
                let leftoverGone = move.phase == OfflineMoves.switched
                    ? deleteMovedSource(locationId: move.from, code: code)
                    : !move.leavesPartial || deleteWorkFolder(locationId: move.to, code: code)
                if !leftoverGone {
                    throw OfflineError(OfflineError.locationUnavailable, "The move's leftover copy cannot be removed yet.")
                }
                moves.moves.removeValue(forKey: code)
                saveMoves()
            }
            if active?.code == code { active?.abort() }
            var filesGone = false
            if available(work.location), let root = rootFor(work.location) {
                do {
                    try Self.deleteWorkFiles(root: root, code: code, manifest: manifest(code))
                    filesGone = true
                } catch {
                    markUnavailableIfGone(work.location)
                    if available(work.location) {
                        throw OfflineError(OfflineError.io, "Could not delete the work's files.")
                    }
                }
            }
            // Files out of reach now are deleted when the location is back, so the work does not come back with them.
            if !filesGone { index.addRemoval(work.location, code) }
            index.works.removeValue(forKey: code)
            manifests.removeValue(forKey: code)
            records.removeValue(forKey: code)
            waitingNetwork.remove(code)
            let recFile = recordFile(code)
            let fm = FileManager.default
            if fm.fileExists(atPath: recFile.path) {
                do {
                    try fm.removeItem(at: recFile)
                } catch {
                    throw OfflineError(OfflineError.io, "Could not delete the work's record.")
                }
            }
            let tmpFile = URL(fileURLWithPath: recFile.path + OfflinePaths.tmpSuffix)
            if fm.fileExists(atPath: tmpFile.path) { try? fm.removeItem(at: tmpFile) }
            releaseUnusedTree(work.location)
            if let move {
                releaseUnusedTree(move.from)
                releaseUnusedTree(move.to)
            }
            saveIndex()
        }
    }

    func list() -> [String: Any] {
        synchronized {
            load()
            availabilityCheckedAt.removeAll()
            let works = Array(index.works.keys).map { summary($0) }
            return ["works": works]
        }
    }

    func work(_ code: String) -> [String: Any] {
        synchronized {
            load()
            guard index.works[code] != nil else {
                return ["work": NSNull()]
            }
            var result = summary(code)
            let manifest = manifest(code)
            let rec = record(code)
            result["work"] = manifest?.work ?? fallbackWorkInfo(code)
            var files: [[String: Any]] = []
            if let manifest {
                for entry in manifest.files {
                    var file: [String: Any] = [
                        "treePath": entry.treePath,
                        "kind": entry.kind,
                        "size": entry.size.map { NSNumber(value: $0) } ?? NSNull(),
                        "state": entry.state,
                        "hasParsedLyrics": entry.parsedLyrics != nil,
                    ]
                    if let lyrics = entry.lyrics { file["lyrics"] = lyrics }
                    files.append(file)
                }
            }
            result["files"] = files
            result["detail"] = rec?.detail ?? NSNull()
            result["servers"] = rec?.servers ?? [:]
            return ["work": result]
        }
    }

    func remap(code: String, mappingValue: [String: Any]?, detail: Any?) throws {
        try synchronized {
            load()
            guard index.works[code] != nil else {
                throw OfflineError(OfflineError.invalidRequest, "Unknown work.")
            }
            let mapping = try normalizeMapping(mappingValue)
            let rec: OfflineRecord
            if let existing = record(code) {
                rec = existing
            } else {
                rec = OfflineRecord(primaryCode: code)
                rec.coverDone = true
                records[code] = rec
            }
            var server = mapping
            server["checkedAt"] = OfflineJson.isoTimestamp()
            let key = OfflineRecord.normalizeServer(OfflineJson.string(mapping, "serverUrl"))
            rec.servers[key] = server
            rec.detail = (detail == nil || detail is NSNull) ? nil : OfflineJson.deepCopy(detail!)
            saveRecord(rec)
        }
    }

    func setServerUnavailable(code: String, serverUrl: String?) throws {
        try synchronized {
            load()
            guard let work = index.works[code] else {
                throw OfflineError(OfflineError.invalidRequest, "Unknown work.")
            }
            let trimmed = serverUrl?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            work.serverUnavailable = trimmed.isEmpty ? nil : OfflineRecord.normalizeServer(trimmed)
            saveIndex()
        }
    }

    func usage() -> [String: Any] {
        synchronized {
            load()
            var total: Int64 = 0
            var byWork: [String: Any] = [:]
            for code in index.works.keys {
                refreshIndexWork(code)
                let bytes = index.works[code]?.bytes ?? 0
                total += bytes
                byWork[code] = NSNumber(value: bytes)
            }
            let free: Any
            if let current = currentLocation, available(current), let bytes = rootFor(current)?.freeBytes() {
                free = NSNumber(value: bytes)
            } else {
                free = NSNull()
            }
            return [
                "total": NSNumber(value: total),
                "byWork": byWork,
                "free": free,
            ]
        }
    }

    // MARK: Moving Downloaded Works

    func move(code: String, requested: [String: Any]) throws {
        try synchronized {
            load()
            guard let work = index.works[code] else {
                throw OfflineError(OfflineError.invalidRequest, "Unknown work.")
            }
            let target = try resolveLocation(requested)
            availabilityCheckedAt.removeValue(forKey: work.location)
            availabilityCheckedAt.removeValue(forKey: target)
            if target == work.location {
                throw OfflineError(OfflineError.invalidRequest, "The work is already there.")
            }
            if let existing = moves.moves[code] {
                if existing.holdsWork {
                    throw OfflineError(OfflineError.busy, "The work is already moving.")
                }
                if existing.phase == OfflineMoves.switched {
                    throw OfflineError(OfflineError.locationUnavailable, "An earlier move is not cleaned up yet.")
                }
                if existing.leavesPartial {
                    if !deleteWorkFolder(locationId: existing.to, code: code) {
                        throw OfflineError(OfflineError.locationUnavailable, "An earlier partial copy cannot be removed yet.")
                    }
                    moves.moves.removeValue(forKey: code)
                    saveMoves()
                }
            }
            if !available(work.location) {
                throw OfflineError(OfflineError.locationUnavailable, "The work's location is unavailable.")
            }
            if !available(target) {
                throw OfflineError(OfflineError.locationUnavailable, "The target location is unavailable.")
            }
            let currentState = state(code).0
            if active?.code == code || currentState == Self.stateQueued || currentState == Self.stateDownloading || currentState == Self.stateWaitingNetwork {
                throw OfflineError(OfflineError.busy, "Pause the download or let it finish first.")
            }
            settleRemovals(target)
            if try targetHolds(locationId: target, code: code) {
                throw OfflineError(OfflineError.targetExists, "The target already has a folder for this work.")
            }
            refreshIndexWork(code)
            let bytes = work.bytes + Self.moveMetadataBytes
            if let free = rootFor(target)?.freeBytes(), bytes + reservedFor(target) + Self.spaceMarginBytes > free {
                throw OfflineError(OfflineError.insufficientSpace, "Not enough free space at the target.")
            }
            let fromLoc = index.location(work.location)
            let toLoc = index.location(target)
            let move = OfflineMoves.Move(from: work.location, fromUri: fromLoc?.uri, to: target, toUri: toLoc?.uri)
            move.totalBytes = work.bytes
            move.queuedAt = nextQueueSequence()
            moves.moves[code] = move
            saveMoves()
            host.scheduleMove()
            emitProgress(code, force: true)
        }
    }

    func cancelMove(_ code: String) throws {
        try synchronized {
            load()
            guard index.works[code] != nil else {
                throw OfflineError(OfflineError.invalidRequest, "Unknown work.")
            }
            guard let move = moves.moves[code], move.visible else { return }
            if move.phase == OfflineMoves.copying {
                move.phase = OfflineMoves.cancelling
                saveMoves()
                if activeMove?.code == code { activeMove?.cancelled = true }
            } else if move.phase != OfflineMoves.cancelling {
                if move.leavesPartial && !deleteWorkFolder(locationId: move.to, code: code) {
                    move.phase = OfflineMoves.discard
                } else {
                    moves.moves.removeValue(forKey: code)
                }
                saveMoves()
                releaseUnusedTree(move.to)
            }
            emitProgress(code, force: true)
        }
    }

    func hasRunnableMove() -> Bool {
        synchronized {
            load()
            return moves.moves.contains { moveRunnable(code: $0.key, move: $0.value) }
        }
    }

    func nextMove() -> MoveJob? {
        synchronized {
            load()
            if activeMove != nil { return nil }
            let sorted = moves.moves.sorted { $0.value.queuedAt < $1.value.queuedAt }
            for (code, move) in sorted {
                guard moveRunnable(code: code, move: move) else { continue }
                guard let source = rootFor(move.from), let target = rootFor(move.to) else { continue }
                let resumed = move.phase == OfflineMoves.copying
                do {
                    if !resumed, try targetHolds(locationId: move.to, code: code) {
                        failMoveLocked(code: code, move: move, error: OfflineError.targetExists)
                        continue
                    }
                } catch let error as OfflineError {
                    failMoveLocked(code: code, move: move, error: error.code)
                    continue
                } catch {
                    failMoveLocked(code: code, move: move, error: OfflineError.locationUnavailable)
                    continue
                }
                guard let currentManifest = manifest(code), let snapshot = currentManifest.copy() else {
                    failMoveLocked(code: code, move: move, error: OfflineError.locationUnavailable)
                    continue
                }
                refreshIndexWork(code)
                let bytes = index.works[code]?.bytes ?? 0
                if !resumed, let free = target.freeBytes(), bytes + Self.moveMetadataBytes + Self.spaceMarginBytes > free {
                    failMoveLocked(code: code, move: move, error: OfflineError.insufficientSpace)
                    continue
                }
                move.phase = OfflineMoves.copying
                move.error = nil
                move.copiedBytes = 0
                move.totalBytes = bytes
                saveMoves()
                activeMove = ActiveMove(code: code)
                emitProgress(code, force: true)
                return MoveJob(code: code, source: source, target: target, manifest: snapshot, resumed: resumed)
            }
            return nil
        }
    }

    func moveShouldContinue(_ code: String) -> Bool {
        synchronized {
            guard let activeMove, activeMove.code == code, !activeMove.cancelled, !activeMove.stopped else {
                return false
            }
            guard let move = moves.moves[code], move.phase == OfflineMoves.copying, index.works[code] != nil else {
                return false
            }
            return true
        }
    }

    func stopActiveMove() {
        synchronized {
            activeMove?.stopped = true
        }
    }

    func moveStarted(_ code: String, totalBytes: Int64) {
        synchronized {
            guard let move = moves.moves[code] else { return }
            move.totalBytes = totalBytes
            move.copiedBytes = 0
            saveMoves()
            emitProgress(code, force: true)
        }
    }

    func moveProgress(_ code: String, copiedBytes: Int64) {
        synchronized {
            guard let move = moves.moves[code] else { return }
            move.copiedBytes = copiedBytes
            emitProgress(code, force: false)
        }
    }

    func switchMove(code: String, copied: [String: String]) -> Bool {
        synchronized {
            guard moveShouldContinue(code),
                  let move = moves.moves[code],
                  let work = index.works[code],
                  let current = manifest(code),
                  work.location == move.from,
                  let moved = current.copy(),
                  let targetRoot = rootFor(move.to)
            else { return false }

            let prefix = code + "/"
            for entry in moved.files {
                if let stored = copied[entry.storedPath], stored.hasPrefix(prefix) {
                    entry.storedPath = String(stored.dropFirst(prefix.count))
                } else if entry.isComplete {
                    return false
                }
                if let parsedKey = entry.parsedLyrics {
                    if let parsed = copied[parsedKey], parsed.hasPrefix(prefix) {
                        entry.parsedLyrics = String(parsed.dropFirst(prefix.count))
                    } else {
                        entry.parsedLyrics = nil
                    }
                }
            }
            if let coverKey = moved.cover {
                if let cover = copied[coverKey], cover.hasPrefix(prefix) {
                    moved.cover = String(cover.dropFirst(prefix.count))
                } else {
                    moved.cover = nil
                }
            }
            do {
                try writeManifest(root: targetRoot, manifest: moved)
            } catch {
                return false
            }
            // The index on disk is the switch point: from here the target is the live copy.
            let fromLocation = work.location
            let fromManifest = manifests[code]
            work.location = move.to
            manifests[code] = moved
            if !writeIndex() {
                // Nothing switched: the source stays live and the mover deletes the target copy with its manifest.
                work.location = fromLocation
                manifests[code] = fromManifest
                return false
            }
            availabilityCheckedAt.removeValue(forKey: move.to)
            move.phase = OfflineMoves.switched
            move.error = nil
            saveMoves()
            return true
        }
    }

    func finishSwitchedMove(code: String, sourceDeleted: Bool) {
        synchronized {
            if activeMove?.code == code { activeMove = nil }
            guard let move = moves.moves[code], move.phase == OfflineMoves.switched else { return }
            if sourceDeleted {
                moves.moves.removeValue(forKey: code)
                releaseUnusedTree(move.from)
                saveIndex()
            }
            saveMoves()
            afterMove(code)
        }
    }

    func endMove(code: String, error: String?, rolledBack: Bool) {
        synchronized {
            if activeMove?.code == code { activeMove = nil }
            guard let move = moves.moves[code], move.phase != OfflineMoves.switched else { return }
            if move.phase == OfflineMoves.cancelling {
                if rolledBack {
                    moves.moves.removeValue(forKey: code)
                } else {
                    move.phase = OfflineMoves.discard
                }
                releaseUnusedTree(move.to)
                saveIndex()
            } else if let error {
                move.phase = OfflineMoves.failed
                move.error = error
                move.partial = !rolledBack
                move.copiedBytes = 0
            } else {
                move.phase = rolledBack ? OfflineMoves.queued : OfflineMoves.copying
                move.copiedBytes = 0
            }
            saveMoves()
            afterMove(code)
        }
    }

    func moveLocationsAvailable(_ code: String) -> Bool {
        synchronized {
            guard let move = moves.moves[code] else { return false }
            availabilityCheckedAt.removeValue(forKey: move.from)
            availabilityCheckedAt.removeValue(forKey: move.to)
            return available(move.from) && available(move.to)
        }
    }

    private func afterMove(_ code: String) {
        if index.works[code] != nil { refreshAndEmit(code) }
        if hasRunnableJob() { host.schedule(wifiOnly: wifiOnly, replace: false) }
    }

    private func failMoveLocked(code: String, move: OfflineMoves.Move, error: String) {
        move.phase = OfflineMoves.failed
        move.error = error
        move.copiedBytes = 0
        saveMoves()
        emitProgress(code, force: true)
    }

    private func moveRunnable(code: String, move: OfflineMoves.Move) -> Bool {
        guard move.phase == OfflineMoves.queued || move.phase == OfflineMoves.copying else { return false }
        guard let work = index.works[code], work.location == move.from else { return false }
        return available(move.from) && available(move.to)
    }

    private func movePending(_ code: String) -> Bool {
        moves.moves[code]?.holdsWork == true
    }

    private func reservedFor(_ locationId: String) -> Int64 {
        var total: Int64 = 0
        for move in moves.moves.values where move.to == locationId && move.holdsWork {
            total += max(0, move.totalBytes - move.copiedBytes) + Self.moveMetadataBytes
        }
        return total
    }

    private func targetHolds(locationId: String, code: String) throws -> Bool {
        guard let root = rootFor(locationId) else {
            throw OfflineError(OfflineError.locationUnavailable, "The target location cannot be read.")
        }
        do {
            return try root.find(parent: "", name: code) != nil
        } catch {
            throw OfflineError(OfflineError.locationUnavailable, "The target location cannot be read.")
        }
    }

    /// Deletes a move's own copy of a work in its target when the location can be reached; returns
    /// whether it is gone. Only a copy the move made, in a folder that did not exist when the move was
    /// accepted, goes this way.
    private func deleteWorkFolder(locationId: String, code: String) -> Bool {
        if index.location(locationId) == nil && locationId != OfflineIndex.privateId { return true }
        availabilityCheckedAt.removeValue(forKey: locationId)
        guard available(locationId), let root = rootFor(locationId) else { return false }
        do {
            try root.delete(code)
            return true
        } catch {
            return false
        }
    }

    /// Deletes what a switched move left in its source when the location can be reached; returns whether
    /// the app's files there are gone. Files the app did not write stay.
    private func deleteMovedSource(locationId: String, code: String) -> Bool {
        if index.location(locationId) == nil && locationId != OfflineIndex.privateId { return true }
        availabilityCheckedAt.removeValue(forKey: locationId)
        guard available(locationId), let root = rootFor(locationId) else { return false }
        do {
            // The source's own manifest names its files; failing that, the live copy names the same tree paths.
            try Self.deleteWorkFiles(root: root, code: code, manifest: readManifestFrom(root: root, code: code) ?? manifest(code))
            return true
        } catch {
            return false
        }
    }

    /// Deletes what the app keeps for a work in `root`: the files its manifest names with their partial
    /// downloads, and the names a work folder reserves for the app (the manifest, the cover, `.kikoto/`).
    /// Anything else in the folder is the user's and stays, and a folder goes only once nothing is left in it.
    static func deleteWorkFiles(root: OfflineRoot, code: String, manifest: OfflineManifest?) throws {
        var folders: Set<String> = [code]
        func deleteFile(_ relative: String) throws {
            let path = code + "/" + relative
            var parent = OfflinePaths.parentOf(path)
            while parent.count > code.count {
                folders.insert(parent)
                parent = OfflinePaths.parentOf(parent)
            }
            if try root.find(parent: OfflinePaths.parentOf(path), name: OfflinePaths.nameOf(path)) != nil {
                try root.delete(path)
            }
        }
        for file in manifest?.files ?? [] {
            try deleteFile(file.storedPath)
            try deleteFile(file.storedPath + OfflinePaths.partSuffix)
        }
        for name in try root.list(code) ?? [] where OfflinePaths.isReservedRootName(name) {
            try root.delete(code + "/" + name)
        }
        let deepestFirst = folders.sorted { left, right in
            let leftDepth = left.filter { $0 == "/" }.count
            let rightDepth = right.filter { $0 == "/" }.count
            return leftDepth != rightDepth ? leftDepth > rightDepth : left < right
        }
        for folder in deepestFirst {
            if let left = try root.list(folder), left.isEmpty {
                try root.delete(folder)
            }
        }
    }

    private func recoverMoves() {
        guard !moves.moves.isEmpty else { return }
        var touched = Set<String>()
        for move in moves.moves.values {
            touched.insert(move.from)
            touched.insert(move.to)
        }
        for code in Array(moves.moves.keys) {
            guard let move = moves.moves[code] else { continue }
            let work = index.works[code]
            var ownCopyInTarget = move.phase == OfflineMoves.copying ||
                move.phase == OfflineMoves.cancelling ||
                move.leavesPartial
            if work == nil {
                if !ownCopyInTarget || deleteWorkFolder(locationId: move.to, code: code) {
                    moves.moves.removeValue(forKey: code)
                } else {
                    move.phase = OfflineMoves.discard
                }
                continue
            }
            if work!.location == move.to {
                // The switch happened: the source is the leftover.
                if deleteMovedSource(locationId: move.from, code: code) {
                    moves.moves.removeValue(forKey: code)
                } else {
                    move.phase = OfflineMoves.switched
                }
                continue
            }
            if work!.location != move.from {
                if !ownCopyInTarget || deleteWorkFolder(locationId: move.to, code: code) {
                    moves.moves.removeValue(forKey: code)
                } else {
                    move.phase = OfflineMoves.discard
                }
                continue
            }
            if move.phase == OfflineMoves.switched {
                move.phase = OfflineMoves.discard
                ownCopyInTarget = true
            }
            guard ownCopyInTarget else { continue }
            let deleted = deleteWorkFolder(locationId: move.to, code: code)
            if move.phase == OfflineMoves.copying {
                if deleted { move.phase = OfflineMoves.queued }
                move.copiedBytes = 0
            } else if move.phase == OfflineMoves.failed {
                if deleted { move.partial = false }
            } else if deleted {
                moves.moves.removeValue(forKey: code)
            } else {
                move.phase = OfflineMoves.discard
            }
        }
        saveMoves()
        for locationId in touched { releaseUnusedTree(locationId) }
    }

    private func journalLocation(id: String, uri: String?) -> String? {
        if let uri {
            return index.treeByUri(uri)?.id
        }
        guard index.location(id) != nil, !id.hasPrefix(OfflineIndex.treePrefix) else { return nil }
        return id
    }

    // MARK: Playback Lookups

    func file(code: String, treePath: String) -> Served? {
        synchronized {
            guard let manifest = playableManifest(code),
                  let entry = manifest.file(treePath),
                  entry.isComplete
            else { return nil }
            return served(code: code, storedPath: entry.storedPath, name: entry.storedPath)
        }
    }

    func lyrics(code: String, treePath: String) -> Served? {
        synchronized {
            guard let manifest = playableManifest(code),
                  let entry = manifest.file(treePath),
                  entry.isComplete,
                  let parsed = entry.parsedLyrics
            else { return nil }
            return served(code: code, storedPath: parsed, name: "lyrics.json")
        }
    }

    func cover(code: String) -> Served? {
        synchronized {
            guard let manifest = playableManifest(code), let cover = manifest.cover else { return nil }
            return served(code: code, storedPath: cover, name: cover)
        }
    }

    private func playableManifest(_ code: String) -> OfflineManifest? {
        load()
        guard let work = index.works[code], available(work.location) else { return nil }
        return manifest(code)
    }

    private func served(code: String, storedPath: String, name: String) -> Served? {
        guard let work = index.works[code], let root = rootFor(work.location) else { return nil }
        return Served(root: root, path: "\(code)/\(storedPath)", name: name)
    }

    // MARK: Downloader Interface

    func nextJob() -> Job? {
        synchronized {
            load()
            if active != nil { return nil }
            let codes = index.works.keys.sorted { left, right in
                let a = record(left)?.queuedAt ?? Int64.max
                let b = record(right)?.queuedAt ?? Int64.max
                return a < b
            }
            for code in codes {
                guard runnable(code), let job = buildJob(code) else { continue }
                active = Transfer(code: code)
                waitingNetwork.remove(code)
                refreshAndEmit(code)
                return job
            }
            return nil
        }
    }

    func hasRunnableJob() -> Bool {
        synchronized {
            load()
            return index.works.keys.contains { runnable($0) }
        }
    }

    func shouldContinue(_ code: String) -> Bool {
        synchronized {
            guard let active, active.code == code, !active.aborted else { return false }
            guard let rec = record(code) else { return false }
            return !manualOffline && !movePending(code) && !rec.paused && rec.error == nil &&
                ownerMatches(rec.owner) && index.works[code] != nil
        }
    }

    func abortActive() {
        synchronized {
            active?.abort()
        }
    }

    func setActiveCancelHandler(code: String, handler: (() -> Void)?) {
        synchronized {
            if let active, active.code == code {
                active.setCancelHandler(handler)
            } else {
                handler?()
            }
        }
    }

    func credentialsFor(_ code: String) -> (serverUrl: String, token: String)? {
        synchronized {
            guard let rec = record(code), ownerMatches(rec.owner) else { return nil }
            return host.credentials()
        }
    }

    /// Records the length and version of the file the part holds bytes of, before any of them are written.
    func recordRemoteFile(code: String, treePath: String, size: Int64?, version: String?) {
        synchronized {
            guard let rec = record(code), let job = rec.files[treePath] else { return }
            job.expectedSize = size
            job.version = version
            saveRecord(rec)
        }
    }

    func progress(code: String, treePath: String, partBytes: Int64) {
        synchronized {
            guard let rec = record(code), let job = rec.files[treePath] else { return }
            job.partBytes = partBytes
            if active?.code == code { active?.treePath = treePath }
            waitingNetwork.remove(code)
            emitProgress(code, force: false)
        }
    }

    func completeFile(code: String, treePath: String, storedPath: String, size: Int64) {
        synchronized {
            guard let manifest = manifest(code), let rec = record(code),
                  let entry = manifest.file(treePath)
            else { return }
            let prefix = code + "/"
            entry.state = OfflineManifest.stateComplete
            entry.size = size
            entry.storedPath = storedPath.hasPrefix(prefix) ? String(storedPath.dropFirst(prefix.count)) : storedPath
            if let job = rec.files[treePath] {
                job.partBytes = 0
                job.error = nil
                job.source = nil
            }
            saveManifestQuietly(code, manifest: manifest)
            saveRecord(rec)
            refreshAndEmit(code)
        }
    }

    func failFile(code: String, treePath: String, error: String) {
        synchronized {
            guard let manifest = manifest(code), let rec = record(code),
                  let entry = manifest.file(treePath)
            else { return }
            entry.state = OfflineManifest.stateFailed
            rec.files[treePath]?.error = error
            saveManifestQuietly(code, manifest: manifest)
            saveRecord(rec)
            refreshAndEmit(code)
        }
    }

    func completeParsedLyrics(code: String, treePath: String, storedPath: String?) {
        synchronized {
            guard let manifest = manifest(code), let rec = record(code),
                  let entry = manifest.file(treePath), let job = rec.files[treePath]
            else { return }
            if let storedPath {
                let prefix = code + "/"
                entry.parsedLyrics = storedPath.hasPrefix(prefix) ? String(storedPath.dropFirst(prefix.count)) : storedPath
                saveManifestQuietly(code, manifest: manifest)
            }
            job.parsedDone = true
            job.parsedSource = nil
            saveRecord(rec)
        }
    }

    func completeCover(code: String, storedPath: String?) {
        synchronized {
            guard let manifest = manifest(code), let rec = record(code) else { return }
            if let storedPath {
                let prefix = code + "/"
                manifest.cover = storedPath.hasPrefix(prefix) ? String(storedPath.dropFirst(prefix.count)) : storedPath
                saveManifestQuietly(code, manifest: manifest)
            }
            rec.coverDone = true
            saveRecord(rec)
            refreshAndEmit(code)
        }
    }

    func failWork(code: String, error: String) {
        synchronized {
            guard let rec = record(code) else { return }
            rec.error = error
            saveRecord(rec)
            refreshAndEmit(code)
        }
    }

    func waitForNetwork(_ code: String) {
        synchronized {
            waitingNetwork.insert(code)
            refreshAndEmit(code)
        }
    }

    func finishJob(_ code: String) {
        synchronized {
            if active?.code == code { active = nil }
            if let rec = record(code) { saveRecord(rec) }
            if index.works[code] != nil { refreshAndEmit(code) }
        }
    }

    func checkLocation(_ code: String) -> Bool {
        synchronized {
            guard let work = index.works[code] else { return false }
            availabilityCheckedAt.removeValue(forKey: work.location)
            return available(work.location)
        }
    }

    private func buildJob(_ code: String) -> Job? {
        guard let manifest = manifest(code), let rec = record(code),
              let work = index.works[code], let root = rootFor(work.location)
        else { return nil }
        var items: [JobItem] = []
        var nextLyrics = manifest.nextParsedLyricsNumber()
        for entry in manifest.files {
            guard let job = rec.files[entry.treePath] else { continue }
            let needsFile = !entry.isComplete && entry.state == OfflineManifest.statePending && job.source != nil
            let parsedPending = job.parsedSource != nil && !job.parsedDone
            if !needsFile && !(entry.isComplete && parsedPending) { continue }
            var parsedPath: String?
            if parsedPending {
                if let existing = entry.parsedLyrics {
                    parsedPath = existing
                } else {
                    parsedPath = OfflineManifest.parsedLyricsPath(nextLyrics)
                    nextLyrics += 1
                }
            }
            items.append(JobItem(
                treePath: entry.treePath,
                storedPath: entry.storedPath,
                complete: entry.isComplete,
                source: job.source,
                expectedSize: job.expectedSize,
                version: job.version,
                parsedSource: job.parsedSource,
                parsedPath: parsedPath
            ))
        }
        let coverSource = rec.coverDone ? nil : rec.coverSource
        if items.isEmpty && coverSource == nil { return nil }
        return Job(code: code, root: root, coverSource: coverSource, items: items)
    }

    private func runnable(_ code: String) -> Bool {
        guard let work = index.works[code], let rec = record(code) else { return false }
        if rec.paused || rec.error != nil || manualOffline || movePending(code) { return false }
        guard ownerMatches(rec.owner), available(work.location) else { return false }
        return hasPendingWork(code: code, record: rec)
    }

    private func hasPendingWork(code: String, record: OfflineRecord) -> Bool {
        guard let manifest = manifest(code) else { return false }
        if !record.coverDone && record.coverSource != nil { return true }
        for entry in manifest.files {
            guard let job = record.files[entry.treePath] else { continue }
            if !entry.isComplete && entry.state == OfflineManifest.statePending && job.source != nil { return true }
            if job.parsedSource != nil && !job.parsedDone && entry.isComplete { return true }
        }
        return false
    }

    private func ownerMatches(_ jobOwner: OfflineRecord.Owner?) -> Bool {
        guard let owner, let jobOwner, owner == jobOwner else { return false }
        guard let creds = host.credentials() else { return false }
        return OfflineRecord.normalizeServer(creds.serverUrl) == owner.serverUrl &&
            !creds.token.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    // MARK: Summaries and States

    private func summary(_ code: String) -> [String: Any] {
        refreshIndexWork(code)
        let work = index.works[code]!
        let (workState, workError) = state(code)
        let location = index.location(work.location) ?? privateLocation()
        return [
            "primaryCode": code,
            "title": work.title,
            "circle": work.circle,
            "location": location.toContract(),
            "state": workState,
            "error": workError ?? NSNull(),
            "downloadedBytes": NSNumber(value: work.bytes),
            "totalBytes": work.totalBytes.map { NSNumber(value: $0) } ?? NSNull(),
            "fileCount": work.fileCount,
            "completeFileCount": work.completeFileCount,
            "hasCover": work.hasCover,
            "downloadedAt": work.downloadedAt,
            "serverUnavailable": work.serverUnavailable ?? NSNull(),
            "move": moveContract(code) ?? NSNull(),
        ]
    }

    private func moveContract(_ code: String) -> [String: Any]? {
        guard let move = moves.moves[code], move.visible,
              let target = index.location(move.to)
        else { return nil }
        let stateName: String
        if move.phase == OfflineMoves.failed { stateName = Self.moveFailed }
        else if move.phase == OfflineMoves.queued { stateName = Self.moveQueued }
        else { stateName = Self.moveMoving }
        return [
            "location": target.toContract(),
            "state": stateName,
            "copiedBytes": NSNumber(value: move.copiedBytes),
            "totalBytes": NSNumber(value: move.totalBytes),
            "error": move.error ?? NSNull(),
        ]
    }

    private func state(_ code: String) -> (String, String?) {
        guard let work = index.works[code] else { return (Self.stateFailed, nil) }
        if !available(work.location) {
            return (Self.stateLocationUnavailable, OfflineError.locationUnavailable)
        }
        let rec = record(code)
        let manifest = manifest(code)
        let pending = rec.map { hasPendingWork(code: code, record: $0) } ?? false
        if let manifest, manifest.allComplete(), !pending {
            return (Self.stateComplete, nil)
        }
        guard let rec, let manifest else { return (Self.stateFailed, nil) }
        if rec.paused { return (Self.statePaused, nil) }
        if let err = rec.error {
            let stateName = err == OfflineError.needsLogin ? Self.stateNeedsLogin : Self.stateFailed
            return (stateName, err)
        }
        if pending && manualOffline { return (Self.stateOfflineMode, nil) }
        if pending && !ownerMatches(rec.owner) { return (Self.stateNeedsLogin, OfflineError.needsLogin) }
        if active?.code == code { return (Self.stateDownloading, nil) }
        if !pending { return (Self.stateFailed, firstFileError(manifest: manifest, record: rec)) }
        if waitingNetwork.contains(code) || !host.networkReady(wifiOnly: wifiOnly) {
            return (Self.stateWaitingNetwork, nil)
        }
        return (Self.stateQueued, nil)
    }

    private func firstFileError(manifest: OfflineManifest, record: OfflineRecord) -> String? {
        for entry in manifest.files where entry.state == OfflineManifest.stateFailed {
            return record.files[entry.treePath]?.error
        }
        return nil
    }

    private func refreshIndexWork(_ code: String) {
        guard let work = index.works[code], let manifest = manifest(code) else { return }
        let rec = record(code)
        work.title = OfflineJson.string(manifest.work, "title", default: "")
        work.circle = OfflineJson.string(manifest.work, "circle", default: "")
        work.fileCount = manifest.files.count
        work.completeFileCount = manifest.completeCount()
        work.hasCover = manifest.cover != nil
        work.downloadedAt = manifest.downloadedAt
        var bytes: Int64 = 0
        var total: Int64? = 0
        for entry in manifest.files {
            let job = rec?.files[entry.treePath]
            if entry.isComplete {
                let size = entry.size ?? 0
                bytes += size
                if let currentTotal = total { total = currentTotal + size }
                continue
            }
            if let job { bytes += job.partBytes }
            let expected = job?.expectedSize ?? entry.size
            if let expected {
                if let currentTotal = total { total = currentTotal + expected }
            } else {
                total = nil
            }
        }
        work.bytes = bytes
        work.totalBytes = total
    }

    private func refreshAndEmit(_ code: String) {
        guard let work = index.works[code] else { return }
        refreshIndexWork(code)
        let previous = work.state
        let next = state(code).0
        work.state = next
        if next != previous { saveIndex() }
        emitProgress(code, force: true)
    }

    private func emitAllIncomplete() {
        for code in index.works.keys where state(code).0 != Self.stateComplete {
            emitProgress(code, force: true)
        }
    }

    private func emitProgress(_ code: String, force: Bool) {
        let now = Date().timeIntervalSinceReferenceDate
        if !force, let last = lastProgressAt[code], now - last < Self.progressInterval { return }
        lastProgressAt[code] = now
        guard let work = index.works[code] else { return }
        refreshIndexWork(code)
        let (workState, workError) = state(code)
        let event: [String: Any] = [
            "primaryCode": code,
            "state": workState,
            "downloadedBytes": NSNumber(value: work.bytes),
            "totalBytes": work.totalBytes.map { NSNumber(value: $0) } ?? NSNull(),
            "currentTreePath": (active?.code == code ? active?.treePath : nil) ?? NSNull(),
            "error": workError ?? NSNull(),
            "move": moveContract(code) ?? NSNull(),
        ]
        host.emit(event: Self.eventProgress, data: event)
    }

    // MARK: Loading, Scanning, and Saving

    private func load() {
        guard !loaded else { return }
        loaded = true
        if !FileManager.default.fileExists(atPath: directory.path) {
            try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        }
        OfflineMetadataFiles.excludeFromBackup(directory)

        if let settings = OfflineMetadataFiles.readPrivate(
            from: directory.appendingPathComponent(Self.settingsFile),
            parse: OfflineJson.parseObject
        ) {
            let stored = OfflineJson.string(settings, "location")
            if settings["locationChosen"] != nil {
                currentLocation = OfflineJson.bool(settings, "locationChosen", default: false) ? stored : nil
            } else {
                currentLocation = (stored == OfflineIndex.privateId) ? nil : stored
            }
            hideFromMedia = OfflineJson.bool(settings, "hideFromMedia", default: true)
            wifiOnly = OfflineJson.bool(settings, "wifiOnly", default: true)
            manualOffline = OfflineJson.bool(settings, "manualOffline", default: false)
            readLocal = OfflineJson.bool(settings, "readLocal", default: true)
            owner = OfflineRecord.Owner.parse(OfflineJson.object(settings, "owner"))
        }

        if let storedMoves = OfflineMetadataFiles.readPrivate(
            from: directory.appendingPathComponent(Self.movesFile),
            parse: OfflineMoves.parse
        ) {
            moves = storedMoves
        }

        if let storedIndex = OfflineMetadataFiles.readPrivate(
            from: directory.appendingPathComponent(Self.indexFile),
            parse: OfflineIndex.parse
        ) {
            index = storedIndex
        } else {
            index = OfflineIndex()
            for (uri, label) in host.grantedTrees() {
                if index.treeByUri(uri) == nil {
                    index.locations.append(OfflineIndex.Location(id: index.nextTreeId(), uri: uri, label: label))
                }
            }
        }
        if index.location(OfflineIndex.privateId) == nil {
            index.locations.insert(privateLocation(), at: 0)
        }
        if let current = currentLocation, index.location(current) == nil {
            currentLocation = nil
        }

        for location in Array(index.locations) {
            scan(location.id)
        }

        for code in Array(moves.moves.keys) {
            guard let move = moves.moves[code] else { continue }
            guard let from = journalLocation(id: move.from, uri: move.fromUri),
                  let to = journalLocation(id: move.to, uri: move.toUri),
                  from != to
            else {
                moves.moves.removeValue(forKey: code)
                continue
            }
            move.from = from
            move.to = to
        }

        recoverMoves()

        for code in index.works.keys {
            if let rec = record(code) { queueSequence = max(queueSequence, rec.queuedAt) }
        }
        for move in moves.moves.values {
            queueSequence = max(queueSequence, move.queuedAt)
        }
        saveIndex()
    }

    private func scan(_ locationId: String) {
        guard available(locationId), let root = rootFor(locationId) else { return }
        settleRemovals(locationId)
        guard let folders = try? root.listFolders() else { return }
        let present = Set(folders)
        for code in folders {
            guard OfflinePaths.isWorkCode(code), index.works[code] == nil, !index.removalPending(locationId, code) else { continue }
            guard let manifest = readManifestFrom(root: root, code: code) else { continue }
            manifests[code] = manifest
            index.works[code] = OfflineIndex.Work(location: locationId)
            refreshIndexWork(code)
        }
        for code in Array(index.works.keys) {
            guard let work = index.works[code], work.location == locationId, !present.contains(code) else { continue }
            do {
                if try root.find(parent: "", name: code) != nil { continue }
            } catch {
                continue
            }
            manifests.removeValue(forKey: code)
            records.removeValue(forKey: code)
            try? FileManager.default.removeItem(at: recordFile(code))
            index.works.removeValue(forKey: code)
        }
    }

    /// Deletes the files of works removed while `locationId` was out of reach, when it can be reached now.
    /// A work whose files cannot be deleted yet stays pending.
    private func settleRemovals(_ locationId: String) {
        guard let codes = index.removals[locationId], available(locationId), let root = rootFor(locationId) else { return }
        var left: [String] = []
        for code in codes {
            do {
                try Self.deleteWorkFiles(root: root, code: code, manifest: readManifestFrom(root: root, code: code))
            } catch {
                // Tried again at the next scan of the location.
                left.append(code)
            }
        }
        index.removals[locationId] = left.isEmpty ? nil : left
        if left.count < codes.count { saveIndex() }
    }

    private func readManifestFrom(root: OfflineRoot, code: String) -> OfflineManifest? {
        guard let manifest = try? OfflineMetadataFiles.read(
            root: root,
            parent: code,
            name: OfflinePaths.manifest,
            parse: OfflineManifest.parse
        ) else { return nil }
        return manifest.primaryCode == code ? manifest : nil
    }

    private func manifest(_ code: String) -> OfflineManifest? {
        if let cached = manifests[code] { return cached }
        guard let work = index.works[code], available(work.location), let root = rootFor(work.location) else { return nil }
        guard let loaded = readManifestFrom(root: root, code: code) else { return nil }
        manifests[code] = loaded
        return loaded
    }

    private func writeManifest(root: OfflineRoot, manifest: OfflineManifest) throws {
        let data = try OfflineJson.serialize(manifest.toJson())
        try OfflineMetadataFiles.write(root: root, parent: manifest.primaryCode, name: OfflinePaths.manifest, data: data)
    }

    private func saveManifestQuietly(_ code: String, manifest: OfflineManifest) {
        guard let work = index.works[code], let root = rootFor(work.location) else { return }
        do {
            try writeManifest(root: root, manifest: manifest)
        } catch {
            markUnavailableIfGone(work.location)
        }
    }

    private func record(_ code: String) -> OfflineRecord? {
        if let cached = records[code] { return cached }
        guard let loaded = OfflineMetadataFiles.readPrivate(from: recordFile(code), parse: OfflineRecord.parse),
              loaded.primaryCode == code
        else { return nil }
        records[code] = loaded
        return loaded
    }

    private func allRecords() -> [OfflineRecord] {
        index.works.keys.compactMap { record($0) }
    }

    private func requireRecord(_ code: String) throws -> OfflineRecord {
        load()
        guard index.works[code] != nil else {
            throw OfflineError(OfflineError.invalidRequest, "Unknown work.")
        }
        guard let rec = record(code) else {
            throw OfflineError(OfflineError.invalidRequest, "The work has no download to change.")
        }
        return rec
    }

    private func saveRecord(_ record: OfflineRecord) {
        if let data = try? OfflineJson.serialize(record.toJson()) {
            try? OfflineMetadataFiles.writePrivate(to: recordFile(record.primaryCode), data: data)
        }
    }

    private func saveIndex() {
        // A lost index is rebuilt from the manifests.
        _ = writeIndex()
    }

    /// Writes the index and says whether it is on disk: a move's switch counts only then.
    private func writeIndex() -> Bool {
        guard let data = try? OfflineJson.serialize(index.toJson()) else { return false }
        do {
            try OfflineMetadataFiles.writePrivate(to: directory.appendingPathComponent(Self.indexFile), data: data)
            return true
        } catch {
            return false
        }
    }

    private func saveSettings() {
        let settings: [String: Any] = [
            "location": currentLocation ?? NSNull(),
            "locationChosen": currentLocation != nil,
            "hideFromMedia": hideFromMedia,
            "wifiOnly": wifiOnly,
            "manualOffline": manualOffline,
            "readLocal": readLocal,
            "owner": owner?.toJson() ?? NSNull(),
        ]
        if let data = try? OfflineJson.serialize(settings) {
            try? OfflineMetadataFiles.writePrivate(to: directory.appendingPathComponent(Self.settingsFile), data: data)
        }
    }

    private func saveMoves() {
        if let data = try? OfflineJson.serialize(moves.toJson()) {
            try? OfflineMetadataFiles.writePrivate(to: directory.appendingPathComponent(Self.movesFile), data: data)
        }
    }

    private func recordFile(_ code: String) -> URL {
        directory.appendingPathComponent(Self.worksDir, isDirectory: true).appendingPathComponent("\(code).json")
    }

    private func nextQueueSequence() -> Int64 {
        let nowMs = Int64(Date().timeIntervalSince1970 * 1000)
        queueSequence = max(queueSequence + 1, nowMs)
        return queueSequence
    }

    // MARK: Location Helpers

    private func privateLocation() -> OfflineIndex.Location {
        OfflineIndex.Location(id: OfflineIndex.privateId, uri: nil, label: nil)
    }

    private func locationInUse(_ locationId: String) -> Bool {
        if locationId == currentLocation || index.hasWorks(in: locationId) { return true }
        // A folder keeps its bookmark until the files of a work removed while it was gone are deleted.
        if index.removals[locationId] != nil { return true }
        for move in moves.moves.values {
            if move.to == locationId && (move.visible || move.leavesPartial) { return true }
            if move.from == locationId && (move.holdsWork || move.phase == OfflineMoves.switched) { return true }
        }
        return false
    }

    private func rootIsTree(_ locationId: String) -> Bool {
        locationId.hasPrefix(OfflineIndex.treePrefix)
    }

    private func rootFor(_ locationId: String) -> OfflineRoot? {
        if locationId == OfflineIndex.privateId { return host.privateRoot() }
        guard let location = index.location(locationId), let uri = location.uri else { return nil }
        return host.treeRoot(uri: uri)
    }

    private func available(_ locationId: String) -> Bool {
        let now = Date().timeIntervalSinceReferenceDate
        if let cached = availability[locationId],
           let checkedAt = availabilityCheckedAt[locationId],
           now - checkedAt < Self.availabilityTTL {
            return cached
        }
        let previous = availability[locationId]
        let root = rootFor(locationId)
        let permitted = !rootIsTree(locationId) || (index.location(locationId)?.uri.map { host.treePermitted(uri: $0) } ?? false)
        let next = root != nil && permitted && root!.available()
        availability[locationId] = next
        availabilityCheckedAt[locationId] = now
        if previous == true && !next {
            announceUnavailable(locationId)
        }
        return next
    }

    private func markUnavailableIfGone(_ locationId: String) {
        availabilityCheckedAt.removeValue(forKey: locationId)
        _ = available(locationId)
    }

    private func announceUnavailable(_ locationId: String) {
        guard let location = index.location(locationId) else { return }
        if let active, let work = index.works[active.code], work.location == locationId {
            active.abort()
        }
        host.emit(event: Self.eventLocationUnavailable, data: ["location": location.toContract()])
    }

    private func releaseUnusedTree(_ locationId: String) {
        guard let location = index.location(locationId), location.isTree else { return }
        guard !locationInUse(locationId) else { return }
        index.locations.removeAll { $0.id == locationId }
        availability.removeValue(forKey: locationId)
        availabilityCheckedAt.removeValue(forKey: locationId)
        if let uri = location.uri { host.releaseTree(uri: uri) }
    }

    // MARK: Request Parsing

    private func parseFiles(_ array: [Any]?) throws -> [FileRequest] {
        guard let array, !array.isEmpty else {
            throw OfflineError(OfflineError.invalidRequest, "A download needs at least one file.")
        }
        var result: [FileRequest] = []
        var seen = Set<String>()
        for raw in array {
            guard let json = raw as? [String: Any],
                  let treePath = OfflineJson.string(json, "treePath"),
                  let kind = OfflineJson.string(json, "kind"),
                  let source = OfflineJson.string(json, "source")
            else {
                throw OfflineError(OfflineError.invalidRequest, "Invalid file request.")
            }
            guard OfflinePaths.isTreePath(treePath), seen.insert(treePath).inserted else {
                throw OfflineError(OfflineError.invalidRequest, "Invalid tree path.")
            }
            guard OfflineManifest.isKind(kind) else {
                throw OfflineError(OfflineError.invalidRequest, "Invalid file kind.")
            }
            guard OfflinePaths.isDownloadSource(source) else {
                throw OfflineError(OfflineError.invalidRequest, "Invalid file route.")
            }
            var size: Int64?
            if let rawSize = json["size"], !(rawSize is NSNull) {
                guard let parsed = OfflineJson.int64(json, "size"), parsed >= 0 else {
                    throw OfflineError(OfflineError.invalidRequest, "Invalid file size.")
                }
                size = parsed
            }
            var parsedLyrics: String?
            if let rawParsed = json["parsedLyrics"], !(rawParsed is NSNull) {
                guard let parsedStr = rawParsed as? String, OfflinePaths.isLyricsSource(parsedStr) else {
                    throw OfflineError(OfflineError.invalidRequest, "Invalid lyrics route.")
                }
                parsedLyrics = parsedStr
            }
            var lyrics: [String]?
            if let rawLyrics = json["lyrics"], !(rawLyrics is NSNull) {
                guard let list = OfflineJson.strings(json, "lyrics") else {
                    throw OfflineError(OfflineError.invalidRequest, "Invalid lyrics order.")
                }
                for path in list where !OfflinePaths.isTreePath(path) {
                    throw OfflineError(OfflineError.invalidRequest, "Invalid lyrics order.")
                }
                lyrics = list
            }
            result.append(FileRequest(
                treePath: treePath,
                kind: kind,
                size: size,
                source: source,
                parsedLyrics: parsedLyrics,
                lyrics: lyrics
            ))
        }
        return result
    }

    private func normalizeWorkInfo(_ json: [String: Any]?) throws -> [String: Any] {
        guard let json, let title = OfflineJson.string(json, "title") else {
            throw OfflineError(OfflineError.invalidRequest, "Missing work details.")
        }
        let voiceActors: [String]
        if let raw = json["voiceActors"], !(raw is NSNull) {
            guard let parsed = OfflineJson.strings(json, "voiceActors") else {
                throw OfflineError(OfflineError.invalidRequest, "Invalid work details.")
            }
            voiceActors = parsed
        } else {
            voiceActors = []
        }
        let tags: [String]
        if let raw = json["tags"], !(raw is NSNull) {
            guard let parsed = OfflineJson.strings(json, "tags") else {
                throw OfflineError(OfflineError.invalidRequest, "Invalid work details.")
            }
            tags = parsed
        } else {
            tags = []
        }
        var result: [String: Any] = [
            "title": title,
            "circle": OfflineJson.string(json, "circle", default: ""),
            "voiceActors": voiceActors,
            "tags": tags,
            "ageRating": OfflineJson.string(json, "ageRating", default: ""),
            "description": OfflineJson.string(json, "description", default: ""),
        ]
        result["releaseDate"] = OfflineJson.string(json, "releaseDate") ?? NSNull()
        result["durationSeconds"] = OfflineJson.double(json, "durationSeconds").map { NSNumber(value: $0) } ?? NSNull()
        return result
    }

    private func normalizeMapping(_ json: [String: Any]?) throws -> [String: Any] {
        guard let json,
              let serverUrl = OfflineJson.string(json, "serverUrl"),
              !serverUrl.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              let workId = OfflineJson.int64(json, "workId"),
              let mediaWorkId = OfflineJson.int64(json, "mediaWorkId"),
              let files = OfflineJson.object(json, "files")
        else {
            throw OfflineError(OfflineError.invalidRequest, "Invalid server mapping.")
        }
        var normalizedFiles: [String: Any] = [:]
        for (treePath, raw) in files {
            let ids = raw as? [String: Any]
            guard OfflinePaths.isTreePath(treePath),
                  let mediaItemId = OfflineJson.int64(ids, "mediaItemId"),
                  let locationId = OfflineJson.int64(ids, "locationId")
            else {
                throw OfflineError(OfflineError.invalidRequest, "Invalid file mapping.")
            }
            normalizedFiles[treePath] = [
                "mediaItemId": NSNumber(value: mediaItemId),
                "locationId": NSNumber(value: locationId),
            ]
        }
        return [
            "serverUrl": OfflineRecord.normalizeServer(serverUrl),
            "workId": NSNumber(value: workId),
            "mediaWorkId": NSNumber(value: mediaWorkId),
            "files": normalizedFiles,
        ]
    }

    private func fallbackWorkInfo(_ code: String) -> [String: Any] {
        let work = index.works[code]
        return [
            "title": work?.title ?? "",
            "circle": work?.circle ?? "",
            "voiceActors": [String](),
            "tags": [String](),
            "releaseDate": NSNull(),
            "ageRating": "",
            "durationSeconds": NSNull(),
            "description": "",
        ]
    }
}
