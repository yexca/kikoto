package com.yexca.kikoto;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.File;
import java.io.IOException;
import java.net.HttpURLConnection;
import java.time.Instant;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.HashSet;
import java.util.Iterator;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeSet;

/**
 * Downloaded works on this device: locations, manifests, private records, the
 * download queue's state, and lookups for offline playback. Every public
 * method is synchronized; file transfers run outside the lock in
 * {@link OfflineDownloader}.
 */
final class OfflineLibrary {
    static final String STATE_QUEUED = "queued";
    static final String STATE_DOWNLOADING = "downloading";
    static final String STATE_PAUSED = "paused";
    static final String STATE_WAITING_NETWORK = "waiting-network";
    static final String STATE_NEEDS_LOGIN = "needs-login";
    static final String STATE_COMPLETE = "complete";
    static final String STATE_FAILED = "failed";
    static final String STATE_LOCATION_UNAVAILABLE = "location-unavailable";
    /** Waiting because the user turned offline mode on; nothing is requested from the server. */
    static final String STATE_OFFLINE_MODE = "offline-mode";

    static final String MOVE_QUEUED = "queued";
    static final String MOVE_MOVING = "moving";
    static final String MOVE_FAILED = "failed";

    static final String EVENT_PROGRESS = "progress";
    static final String EVENT_LOCATION_UNAVAILABLE = "locationUnavailable";

    private static final String INDEX_FILE = "index.json";
    private static final String SETTINGS_FILE = "settings.json";
    private static final String MOVES_FILE = "moves.json";
    /** Room a moved work needs beyond its files: the manifest and metadata. */
    private static final long MOVE_METADATA_BYTES = 1024L * 1024;
    private static final String WORKS_DIR = "works";
    private static final long AVAILABILITY_TTL_MS = 2_000L;
    private static final long PROGRESS_INTERVAL_MS = 500L;
    /** Room left free on the volume beyond the download itself. */
    static final long SPACE_MARGIN_BYTES = 16L * 1024 * 1024;

    /** What the library needs from Android. Tests provide their own. */
    interface Host {
        OfflineRoot privateRoot();

        /** The SD card's app-specific folder, or null when the device has none. */
        OfflineRoot sdcardRoot();

        OfflineRoot treeRoot(String uri);

        /** Whether the app still holds a persistable read and write grant for the tree. */
        boolean treePermitted(String uri);

        /** Granted trees as {uri, label} pairs, used to rebuild a lost index. */
        List<String[]> grantedTrees();

        void releaseTree(String uri);

        /** The stored server address and session token, or null when either is missing. */
        String[] credentials();

        boolean networkReady(boolean wifiOnly);

        /** Asks the scheduler to run the downloader; {@code replace} restarts it with new constraints. */
        void schedule(boolean wifiOnly, boolean replace);

        /** Asks the scheduler to run the mover, which needs no network. */
        void scheduleMove();

        void requestNotificationPermission();

        void emit(String event, JSONObject data);
    }

    private final File directory;
    private final Host host;
    private boolean loaded;
    private OfflineIndex index;
    /** Where new downloads go; null until the user chooses. */
    private String currentLocation;
    private boolean hideFromMedia = true;
    private boolean wifiOnly = true;
    /** The user turned offline mode on: the downloader makes no request. */
    private boolean manualOffline;
    /** Whether the web app plays downloaded copies while the server is reachable. */
    private boolean readLocal = true;
    private OfflineMoves moves = new OfflineMoves();
    private ActiveMove activeMove;
    private OfflineRecord.Owner owner;
    private boolean notificationsRequested;
    private final Map<String, OfflineRecord> records = new HashMap<>();
    private final Map<String, OfflineManifest> manifests = new HashMap<>();
    private final Map<String, Boolean> availability = new HashMap<>();
    private final Map<String, Long> availabilityCheckedAt = new HashMap<>();
    private final Set<String> waitingNetwork = new HashSet<>();
    private final Map<String, Long> lastProgressAt = new HashMap<>();
    private long queueSequence;
    private Transfer active;

    /** @param directory the private {@code offline/} folder in app storage */
    OfflineLibrary(File directory, Host host) {
        this.directory = directory;
        this.host = host;
    }

    // ----- Locations and options -----

    synchronized JSONObject locations() {
        load();
        availabilityCheckedAt.clear();
        JSONObject result = new JSONObject();
        OfflineIndex.Location current = currentLocation == null ? null : index.location(currentLocation);
        boolean currentAvailable = current != null && available(current.id);
        OfflineJson.put(result, "current", current == null ? null : current.toContract());
        OfflineJson.put(result, "currentAvailable", currentAvailable);
        OfflineRoot sdcard = host.sdcardRoot();
        OfflineJson.put(result, "sdcardAvailable", sdcard != null && sdcard.available());
        OfflineJson.put(result, "hideFromMediaSupported", true);
        JSONArray trees = new JSONArray();
        for (OfflineIndex.Location location : index.locations) {
            if (!location.isTree() || !host.treePermitted(location.uri)) continue;
            if (!locationInUse(location.id)) continue;
            trees.put(location.toContract());
        }
        OfflineJson.put(result, "trees", trees);
        OfflineRoot root = current == null ? null : rootFor(current.id);
        OfflineJson.put(result, "free", root == null || !currentAvailable ? null : root.freeBytes());
        return result;
    }

    /**
     * Registers a tree the user granted, and adds the works it already holds,
     * which restores the list after a reinstall.
     */
    synchronized JSONObject addTree(String uri, String label) {
        load();
        OfflineIndex.Location location = index.treeByUri(uri);
        if (location == null) {
            location = new OfflineIndex.Location(index.nextTreeId(), uri, label);
            index.locations.add(location);
        } else if (label != null && !label.isEmpty()) {
            location.label = label;
        }
        availabilityCheckedAt.remove(location.id);
        scan(location.id);
        saveIndex();
        return location.toContract();
    }

    /** Where new downloads go from now on; downloads already made stay where they are. */
    synchronized void setLocation(JSONObject requested) throws OfflineException {
        load();
        String nextId = resolveLocation(requested);
        String previous = currentLocation;
        currentLocation = nextId;
        saveSettings();
        if (previous != null) releaseUnusedTree(previous);
        saveIndex();
    }

    /** The index id of a contract location the app can write to now, registering it when it is new. */
    private String resolveLocation(JSONObject requested) throws OfflineException {
        String kind = OfflineJson.string(requested, "kind");
        String nextId;
        if (OfflineIndex.PRIVATE.equals(kind)) {
            nextId = OfflineIndex.PRIVATE;
        } else if (OfflineIndex.SDCARD.equals(kind)) {
            OfflineRoot sdcard = host.sdcardRoot();
            if (sdcard == null || !sdcard.available()) {
                throw new OfflineException(OfflineException.LOCATION_UNAVAILABLE, "The SD card is unavailable.");
            }
            if (index.location(OfflineIndex.SDCARD) == null) index.locations.add(new OfflineIndex.Location(OfflineIndex.SDCARD, null, null));
            nextId = OfflineIndex.SDCARD;
        } else if ("tree".equals(kind)) {
            String uri = OfflineJson.string(requested, "uri");
            if (uri == null || uri.isEmpty()) throw new OfflineException(OfflineException.INVALID_REQUEST, "A folder location needs its URI.");
            if (!host.treePermitted(uri)) throw new OfflineException(OfflineException.LOCATION_UNAVAILABLE, "The folder is no longer granted.");
            OfflineIndex.Location location = index.treeByUri(uri);
            if (location == null) {
                location = new OfflineIndex.Location(index.nextTreeId(), uri, OfflineJson.string(requested, "label", ""));
                index.locations.add(location);
            }
            nextId = location.id;
        } else {
            throw new OfflineException(OfflineException.INVALID_REQUEST, "Unknown location kind.");
        }
        return nextId;
    }

    synchronized JSONObject options() {
        load();
        JSONObject result = new JSONObject();
        OfflineJson.put(result, "hideFromMedia", hideFromMedia);
        OfflineJson.put(result, "wifiOnly", wifiOnly);
        OfflineJson.put(result, "manualOffline", manualOffline);
        OfflineJson.put(result, "readLocal", readLocal);
        return result;
    }

    /** Changes the options given; a null keeps that option as it is. */
    synchronized void setOptions(Boolean nextHideFromMedia, Boolean nextWifiOnly, Boolean nextManualOffline, Boolean nextReadLocal) {
        load();
        boolean hideChanged = nextHideFromMedia != null && hideFromMedia != nextHideFromMedia;
        boolean wifiChanged = nextWifiOnly != null && wifiOnly != nextWifiOnly;
        boolean offlineChanged = nextManualOffline != null && manualOffline != nextManualOffline;
        if (nextHideFromMedia != null) hideFromMedia = nextHideFromMedia;
        if (nextWifiOnly != null) wifiOnly = nextWifiOnly;
        if (nextManualOffline != null) manualOffline = nextManualOffline;
        if (nextReadLocal != null) readLocal = nextReadLocal;
        saveSettings();
        if (hideChanged) {
            for (OfflineIndex.Location location : index.locations) {
                if (location.isTree() && available(location.id)) applyNoMedia(rootFor(location.id));
            }
        }
        // Offline mode cuts the running download, so not one more request reaches the server.
        if (offlineChanged && manualOffline && active != null) active.abort();
        if (wifiChanged || offlineChanged) {
            waitingNetwork.clear();
            if (hasRunnableJob()) host.schedule(wifiOnly, wifiChanged);
            emitAllIncomplete();
        }
    }

    synchronized boolean manualOffline() {
        load();
        return manualOffline;
    }

    synchronized void setOwner(OfflineRecord.Owner next) {
        load();
        boolean changed = !(next == null ? owner == null : next.equals(owner));
        owner = next;
        if (changed) {
            saveSettings();
            if (active != null) {
                OfflineRecord record = record(active.code);
                if (record == null || !ownerMatches(record.owner)) active.abort();
            }
        }
        // Signing in again, even as the same account, ends a pause the server's refusal caused.
        boolean cleared = false;
        for (OfflineRecord record : allRecords()) {
            if (OfflineException.NEEDS_LOGIN.equals(record.error) && next != null && next.equals(record.owner)) {
                record.error = null;
                saveRecord(record);
                cleared = true;
            }
        }
        if (!changed && !cleared) return;
        if (hasRunnableJob()) host.schedule(wifiOnly, false);
        emitAllIncomplete();
    }

    synchronized boolean wifiOnly() {
        load();
        return wifiOnly;
    }

    // ----- Queue -----

    synchronized void enqueue(JSONObject request) throws OfflineException {
        load();
        String code = OfflineJson.string(request, "primaryCode");
        if (!OfflinePaths.isWorkCode(code)) throw invalid("Invalid primary code.");
        JSONObject work = normalizeWorkInfo(OfflineJson.object(request, "work"));
        JSONObject mapping = normalizeMapping(OfflineJson.object(request, "mapping"));
        List<FileRequest> files = parseFiles(OfflineJson.array(request, "files"));
        String cover = request.has("cover") && !request.isNull("cover") ? OfflineJson.string(request, "cover") : null;
        if (request.has("cover") && !request.isNull("cover") && !OfflinePaths.isCoverSource(cover)) throw invalid("Invalid cover route.");
        Object detail = request.has("detail") ? OfflineJson.copy(request.opt("detail")) : JSONObject.NULL;

        String mappingServer = OfflineJson.string(mapping, "serverUrl");
        if (owner == null || !owner.serverUrl.equals(OfflineRecord.normalizeServer(mappingServer))) {
            throw new OfflineException(OfflineException.NEEDS_LOGIN, "Sign in to this server to download.");
        }

        OfflineIndex.Work existing = index.works.get(code);
        String locationId;
        if (existing == null) {
            // A first download never falls back to a location the user did not choose.
            if (currentLocation == null || index.location(currentLocation) == null || !available(currentLocation)) {
                throw new OfflineException(OfflineException.LOCATION_REQUIRED, "Choose where downloads go.");
            }
            locationId = currentLocation;
        } else {
            if (movePending(code)) throw new OfflineException(OfflineException.BUSY, "The work is being moved.");
            locationId = existing.location;
            if (!available(locationId)) {
                throw new OfflineException(OfflineException.LOCATION_UNAVAILABLE, "The download location is unavailable.");
            }
        }
        OfflineRoot root = rootFor(locationId);
        if (existing == null) {
            settleRemovals(locationId);
            if (index.removalPending(locationId, code)) {
                throw new OfflineException(OfflineException.IO, "The work's earlier copy could not be deleted yet.");
            }
        }
        OfflineManifest manifest = existing == null ? readManifestFrom(root, code) : manifest(code);
        if (manifest == null && existing != null) {
            throw new OfflineException(OfflineException.LOCATION_UNAVAILABLE, "The work's manifest cannot be read.");
        }
        if (manifest == null && targetHolds(locationId, code)) {
            // A folder without the work's manifest is not the app's: downloading into it could replace the user's files.
            throw new OfflineException(OfflineException.TARGET_EXISTS, "The location already has a folder for this work.");
        }
        // A record left from an earlier download of this work keeps its server mappings.
        OfflineRecord record = record(code);
        if (record == null) record = new OfflineRecord(code);
        // What another account queued names files by that server's ids, which mean other files here.
        boolean rebinding = !owner.equals(record.owner);
        boolean sameServer = record.owner != null && record.owner.serverUrl.equals(owner.serverUrl);
        Set<String> requested = new HashSet<>();
        for (FileRequest file : files) requested.add(file.treePath);

        long needed = 0;
        // Partial downloads that came from another server or another file start over.
        Set<String> restarted = new HashSet<>();
        List<String> staleParts = new ArrayList<>();
        for (FileRequest file : files) {
            OfflineManifest.FileEntry entry = manifest == null ? null : manifest.file(file.treePath);
            if (entry != null && entry.complete()) continue;
            OfflineRecord.JobFile job = record.files.get(file.treePath);
            boolean keepsPart = job != null && sameServer && file.source.equals(job.source);
            if (entry != null && !keepsPart) {
                restarted.add(file.treePath);
                staleParts.add(entry.storedPath);
            }
            long size = file.size == null ? 0 : file.size;
            needed += Math.max(0, size - (keepsPart ? job.partBytes : 0));
        }
        // A file queued for the earlier owner that this request does not name is dropped.
        Set<String> dropped = new HashSet<>();
        if (rebinding && manifest != null) {
            for (OfflineManifest.FileEntry entry : manifest.files) {
                if (entry.complete() || requested.contains(entry.treePath)) continue;
                dropped.add(entry.treePath);
                staleParts.add(entry.storedPath);
            }
        }
        Long free = root.freeBytes();
        if (free != null && needed > 0 && needed + SPACE_MARGIN_BYTES > free) {
            throw new OfflineException(OfflineException.INSUFFICIENT_SPACE, "Not enough free space for this download.");
        }
        if (!staleParts.isEmpty()) {
            if (active != null && active.code.equals(code)) active.abort();
            try {
                for (String storedPath : staleParts) deletePart(root, code, storedPath);
            } catch (IOException error) {
                markUnavailableIfGone(locationId);
                throw new OfflineException(
                    available(locationId) ? OfflineException.IO : OfflineException.LOCATION_UNAVAILABLE,
                    "Could not discard a partial download."
                );
            }
        }

        if (manifest == null) manifest = new OfflineManifest(code, Instant.now().toString(), work);
        manifest.work = work;
        if (!dropped.isEmpty()) {
            manifest.files.removeIf(entry -> dropped.contains(entry.treePath));
            for (String treePath : dropped) record.files.remove(treePath);
        }
        if (rebinding) {
            // Lyrics and covers still to fetch were routes on the earlier server; this request names them again.
            for (OfflineRecord.JobFile job : record.files.values()) {
                if (!job.parsedDone) job.parsedSource = null;
            }
            if (!record.coverDone) record.coverSource = null;
        }
        for (FileRequest file : files) {
            OfflineManifest.FileEntry entry = manifest.file(file.treePath);
            if (entry == null) {
                entry = new OfflineManifest.FileEntry(file.treePath, OfflinePaths.storedPath(file.treePath, manifest.storedPaths()), file.kind);
                entry.size = file.size;
                manifest.files.add(entry);
            } else if (!entry.complete()) {
                entry.state = OfflineManifest.STATE_PENDING;
                if (file.size != null) entry.size = file.size;
            }
            if (file.lyrics != null) entry.lyrics = new ArrayList<>(file.lyrics);
            OfflineRecord.JobFile job = record.files.get(file.treePath);
            if (job == null) {
                job = new OfflineRecord.JobFile();
                record.files.put(file.treePath, job);
            }
            if (!entry.complete()) {
                job.source = file.source;
                job.error = null;
                if (restarted.contains(file.treePath)) {
                    job.partBytes = 0;
                    job.expectedSize = null;
                    job.version = null;
                }
            }
            if (file.parsedLyrics != null && (entry.parsedLyrics == null || !job.parsedDone)) {
                job.parsedSource = file.parsedLyrics;
                job.parsedDone = false;
            }
        }
        // A lyrics order lists downloaded files only.
        Set<String> treePaths = new HashSet<>();
        for (OfflineManifest.FileEntry entry : manifest.files) treePaths.add(entry.treePath);
        for (OfflineManifest.FileEntry entry : manifest.files) {
            if (entry.lyrics == null) continue;
            List<String> kept = new ArrayList<>();
            for (String path : entry.lyrics) {
                if (treePaths.contains(path) && !kept.contains(path)) kept.add(path);
            }
            entry.lyrics = kept;
        }
        if (cover != null && manifest.cover == null) {
            record.coverSource = cover;
            record.coverDone = false;
        }
        record.owner = owner;
        record.detail = detail;
        JSONObject server = OfflineJson.copyObject(mapping);
        OfflineJson.put(server, "checkedAt", Instant.now().toString());
        OfflineJson.put(record.servers, OfflineRecord.normalizeServer(mappingServer), server);
        record.paused = false;
        record.error = null;
        record.queuedAt = nextQueueSequence();

        if (rootIsTree(locationId)) applyNoMedia(root);
        try {
            writeManifest(root, manifest);
        } catch (IOException error) {
            markUnavailableIfGone(locationId);
            throw new OfflineException(
                available(locationId) ? OfflineException.IO : OfflineException.LOCATION_UNAVAILABLE,
                "Could not write the work's manifest."
            );
        }
        manifests.put(code, manifest);
        records.put(code, record);
        saveRecord(record);
        if (existing == null) index.works.put(code, new OfflineIndex.Work(locationId));
        refreshIndexWork(code);
        saveIndex();
        if (!notificationsRequested) {
            notificationsRequested = true;
            saveSettings();
            host.requestNotificationPermission();
        }
        if (!manualOffline) host.schedule(wifiOnly, false);
        emitProgress(code, true);
    }

    synchronized void pause(String code) throws OfflineException {
        OfflineRecord record = requireRecord(code);
        record.paused = true;
        saveRecord(record);
        if (active != null && active.code.equals(code)) active.abort();
        refreshAndEmit(code);
    }

    synchronized void resume(String code) throws OfflineException {
        OfflineRecord record = requireRecord(code);
        record.paused = false;
        record.error = null;
        waitingNetwork.remove(code);
        OfflineManifest manifest = manifest(code);
        if (manifest != null) {
            boolean changed = false;
            for (OfflineManifest.FileEntry entry : manifest.files) {
                OfflineRecord.JobFile job = record.files.get(entry.treePath);
                if (OfflineManifest.STATE_FAILED.equals(entry.state) && job != null && job.source != null) {
                    entry.state = OfflineManifest.STATE_PENDING;
                    job.error = null;
                    changed = true;
                }
            }
            if (changed) saveManifestQuietly(code, manifest);
        }
        saveRecord(record);
        if (hasRunnableJob()) host.schedule(wifiOnly, false);
        refreshAndEmit(code);
    }

    /** Deletes the work's files, manifest, and mappings. */
    synchronized void remove(String code) throws OfflineException {
        load();
        OfflineIndex.Work work = index.works.get(code);
        if (work == null) throw invalid("Unknown work.");
        OfflineMoves.Move move = moves.moves.get(code);
        if (move != null && (OfflineMoves.COPYING.equals(move.phase) || OfflineMoves.CANCELLING.equals(move.phase))) {
            throw new OfflineException(OfflineException.BUSY, "Cancel the move first.");
        }
        if (move != null) {
            // Keep the journal and folder grant until the move's own leftover is gone.
            boolean leftoverGone = OfflineMoves.SWITCHED.equals(move.phase)
                ? deleteMovedSource(move.from, code)
                : !move.leavesPartial() || deleteWorkFolder(move.to, code);
            if (!leftoverGone) {
                throw new OfflineException(OfflineException.LOCATION_UNAVAILABLE, "The move's leftover copy cannot be removed yet.");
            }
            moves.moves.remove(code);
            saveMoves();
        }
        if (active != null && active.code.equals(code)) active.abort();
        boolean filesGone = false;
        if (available(work.location)) {
            try {
                deleteWorkFiles(rootFor(work.location), code, manifest(code), true);
                filesGone = true;
            } catch (IOException error) {
                markUnavailableIfGone(work.location);
                if (available(work.location)) throw new OfflineException(OfflineException.IO, "Could not delete the work's files.");
            }
        }
        // Files out of reach now are deleted when the location is back, so the work does not come back with them.
        if (!filesGone) index.addRemoval(work.location, code);
        index.works.remove(code);
        manifests.remove(code);
        records.remove(code);
        waitingNetwork.remove(code);
        File recordFile = recordFile(code);
        if (!recordFile.delete() && recordFile.exists()) {
            throw new OfflineException(OfflineException.IO, "Could not delete the work's record.");
        }
        new File(recordFile.getPath() + OfflineMetadataFiles.TMP_SUFFIX).delete();
        releaseUnusedTree(work.location);
        if (move != null) {
            releaseUnusedTree(move.from);
            releaseUnusedTree(move.to);
        }
        saveIndex();
    }

    synchronized JSONObject list() {
        load();
        // A listing looks at every location again, so a removed card or revoked folder shows at once.
        availabilityCheckedAt.clear();
        JSONArray works = new JSONArray();
        for (String code : new ArrayList<>(index.works.keySet())) works.put(summary(code));
        JSONObject result = new JSONObject();
        OfflineJson.put(result, "works", works);
        return result;
    }

    synchronized JSONObject work(String code) {
        load();
        JSONObject result = new JSONObject();
        if (!index.works.containsKey(code)) {
            OfflineJson.put(result, "work", null);
            return result;
        }
        JSONObject work = summary(code);
        OfflineManifest manifest = manifest(code);
        OfflineRecord record = record(code);
        OfflineJson.put(work, "work", manifest == null ? fallbackWorkInfo(code) : manifest.work);
        JSONArray files = new JSONArray();
        if (manifest != null) {
            for (OfflineManifest.FileEntry entry : manifest.files) {
                JSONObject file = new JSONObject();
                OfflineJson.put(file, "treePath", entry.treePath);
                OfflineJson.put(file, "kind", entry.kind);
                OfflineJson.put(file, "size", entry.size);
                OfflineJson.put(file, "state", entry.state);
                if (entry.lyrics != null) OfflineJson.put(file, "lyrics", OfflineJson.toArray(entry.lyrics));
                OfflineJson.put(file, "hasParsedLyrics", entry.parsedLyrics != null);
                files.put(file);
            }
        }
        OfflineJson.put(work, "files", files);
        OfflineJson.put(work, "detail", record == null || record.detail == null ? null : record.detail);
        OfflineJson.put(work, "servers", record == null ? new JSONObject() : record.servers);
        OfflineJson.put(result, "work", work);
        return result;
    }

    synchronized void remap(String code, JSONObject mappingValue, Object detail) throws OfflineException {
        load();
        if (!index.works.containsKey(code)) throw invalid("Unknown work.");
        JSONObject mapping = normalizeMapping(mappingValue);
        OfflineRecord record = record(code);
        if (record == null) {
            record = new OfflineRecord(code);
            record.coverDone = true;
            records.put(code, record);
        }
        JSONObject server = OfflineJson.copyObject(mapping);
        OfflineJson.put(server, "checkedAt", Instant.now().toString());
        OfflineJson.put(record.servers, OfflineRecord.normalizeServer(OfflineJson.string(mapping, "serverUrl")), server);
        record.detail = detail == null || detail == JSONObject.NULL ? null : OfflineJson.copy(detail);
        saveRecord(record);
    }

    synchronized void setServerUnavailable(String code, String serverUrl) throws OfflineException {
        load();
        OfflineIndex.Work work = index.works.get(code);
        if (work == null) throw invalid("Unknown work.");
        work.serverUnavailable = serverUrl == null || serverUrl.trim().isEmpty() ? null : OfflineRecord.normalizeServer(serverUrl);
        saveIndex();
    }

    synchronized JSONObject usage() {
        load();
        long total = 0;
        JSONObject byWork = new JSONObject();
        for (String code : index.works.keySet()) {
            refreshIndexWork(code);
            long bytes = index.works.get(code).bytes;
            total += bytes;
            OfflineJson.put(byWork, code, bytes);
        }
        JSONObject result = new JSONObject();
        OfflineJson.put(result, "total", total);
        OfflineJson.put(result, "byWork", byWork);
        OfflineRoot root = currentLocation == null ? null : rootFor(currentLocation);
        OfflineJson.put(result, "free", root == null || !available(currentLocation) ? null : root.freeBytes());
        return result;
    }

    // ----- Moving downloaded works -----

    /**
     * Queues a move of a downloaded work to another location. The work keeps
     * playing from where it is until the copy is complete and checked.
     */
    synchronized void move(String code, JSONObject requested) throws OfflineException {
        load();
        OfflineIndex.Work work = index.works.get(code);
        if (work == null) throw invalid("Unknown work.");
        String target = resolveLocation(requested);
        availabilityCheckedAt.remove(work.location);
        availabilityCheckedAt.remove(target);
        if (target.equals(work.location)) throw invalid("The work is already there.");
        OfflineMoves.Move existing = moves.moves.get(code);
        if (existing != null && existing.holdsWork()) throw new OfflineException(OfflineException.BUSY, "The work is already moving.");
        if (existing != null && OfflineMoves.SWITCHED.equals(existing.phase)) {
            // The old copy of an earlier move is still waiting to be deleted.
            throw new OfflineException(OfflineException.LOCATION_UNAVAILABLE, "An earlier move is not cleaned up yet.");
        }
        if (existing != null && existing.leavesPartial()) {
            // An earlier attempt's partial copy is the app's own: it goes before anything else is checked.
            if (!deleteWorkFolder(existing.to, code)) {
                throw new OfflineException(OfflineException.LOCATION_UNAVAILABLE, "An earlier partial copy cannot be removed yet.");
            }
            moves.moves.remove(code);
            saveMoves();
        }
        if (!available(work.location)) throw new OfflineException(OfflineException.LOCATION_UNAVAILABLE, "The work's location is unavailable.");
        if (!available(target)) throw new OfflineException(OfflineException.LOCATION_UNAVAILABLE, "The target location is unavailable.");
        String state = state(code)[0];
        if ((active != null && active.code.equals(code)) || STATE_QUEUED.equals(state) || STATE_DOWNLOADING.equals(state) || STATE_WAITING_NETWORK.equals(state)) {
            throw new OfflineException(OfflineException.BUSY, "Pause the download or let it finish first.");
        }
        settleRemovals(target);
        if (targetHolds(target, code)) {
            throw new OfflineException(OfflineException.TARGET_EXISTS, "The target already has a folder for this work.");
        }
        refreshIndexWork(code);
        long bytes = work.bytes + MOVE_METADATA_BYTES;
        Long free = rootFor(target).freeBytes();
        if (free != null && bytes + reservedFor(target) + SPACE_MARGIN_BYTES > free) {
            throw new OfflineException(OfflineException.INSUFFICIENT_SPACE, "Not enough free space at the target.");
        }
        OfflineIndex.Location fromLocation = index.location(work.location);
        OfflineMoves.Move move = new OfflineMoves.Move(
            work.location,
            fromLocation == null ? null : fromLocation.uri,
            target,
            index.location(target).uri
        );
        move.totalBytes = work.bytes;
        move.queuedAt = nextQueueSequence();
        moves.moves.put(code, move);
        saveMoves();
        host.scheduleMove();
        emitProgress(code, true);
    }

    /**
     * Cancels a move. A waiting or failed move is dropped; a running one stops
     * and its partial copy is deleted, so the work stays where it was.
     */
    synchronized void cancelMove(String code) throws OfflineException {
        load();
        if (!index.works.containsKey(code)) throw invalid("Unknown work.");
        OfflineMoves.Move move = moves.moves.get(code);
        if (move == null || !move.visible()) return;
        if (OfflineMoves.COPYING.equals(move.phase)) {
            move.phase = OfflineMoves.CANCELLING;
            saveMoves();
            if (activeMove != null && activeMove.code.equals(code)) activeMove.cancelled = true;
        } else if (!OfflineMoves.CANCELLING.equals(move.phase)) {
            if (move.leavesPartial() && !deleteWorkFolder(move.to, code)) {
                move.phase = OfflineMoves.DISCARD;
            } else {
                moves.moves.remove(code);
            }
            saveMoves();
            releaseUnusedTree(move.to);
        }
        emitProgress(code, true);
    }

    synchronized boolean hasRunnableMove() {
        load();
        for (Map.Entry<String, OfflineMoves.Move> entry : moves.moves.entrySet()) {
            if (moveRunnable(entry.getKey(), entry.getValue())) return true;
        }
        return false;
    }

    /** The next move to run, marked as copying, or null when none can run now. */
    synchronized MoveJob nextMove() {
        load();
        if (activeMove != null) return null;
        List<Map.Entry<String, OfflineMoves.Move>> entries = new ArrayList<>(moves.moves.entrySet());
        Collections.sort(entries, (left, right) -> Long.compare(left.getValue().queuedAt, right.getValue().queuedAt));
        for (Map.Entry<String, OfflineMoves.Move> entry : entries) {
            String code = entry.getKey();
            OfflineMoves.Move move = entry.getValue();
            if (!moveRunnable(code, move)) continue;
            OfflineRoot target = rootFor(move.to);
            boolean resumed = OfflineMoves.COPYING.equals(move.phase);
            boolean taken;
            try {
                taken = !resumed && targetHolds(move.to, code);
            } catch (OfflineException error) {
                failMoveLocked(code, move, error.code);
                continue;
            }
            if (taken) {
                failMoveLocked(code, move, OfflineException.TARGET_EXISTS);
                continue;
            }
            OfflineManifest manifest = manifest(code);
            if (manifest == null) {
                failMoveLocked(code, move, OfflineException.LOCATION_UNAVAILABLE);
                continue;
            }
            refreshIndexWork(code);
            long bytes = index.works.get(code).bytes;
            Long free = target.freeBytes();
            // A copy cut short earlier is deleted before the space is counted.
            if (!resumed && free != null && bytes + MOVE_METADATA_BYTES + SPACE_MARGIN_BYTES > free) {
                failMoveLocked(code, move, OfflineException.INSUFFICIENT_SPACE);
                continue;
            }
            move.phase = OfflineMoves.COPYING;
            move.error = null;
            move.copiedBytes = 0;
            move.totalBytes = bytes;
            saveMoves();
            activeMove = new ActiveMove(code);
            if (move.to.startsWith(OfflineIndex.TREE_PREFIX)) applyNoMedia(target);
            emitProgress(code, true);
            OfflineManifest snapshot = OfflineManifest.parse(manifest.toJson().toString());
            return new MoveJob(code, rootFor(move.from), target, snapshot, resumed);
        }
        return null;
    }

    /** Whether the running move of {@code code} may go on. */
    synchronized boolean moveShouldContinue(String code) {
        if (activeMove == null || !activeMove.code.equals(code) || activeMove.cancelled || activeMove.stopped) return false;
        OfflineMoves.Move move = moves.moves.get(code);
        return move != null && OfflineMoves.COPYING.equals(move.phase) && index.works.containsKey(code);
    }

    /** Stops the running move, as when the scheduler stops the mover; the move waits for its next run. */
    synchronized void stopActiveMove() {
        if (activeMove != null) activeMove.stopped = true;
    }

    synchronized void moveStarted(String code, long totalBytes) {
        OfflineMoves.Move move = moves.moves.get(code);
        if (move == null) return;
        move.totalBytes = totalBytes;
        move.copiedBytes = 0;
        saveMoves();
        emitProgress(code, true);
    }

    synchronized void moveProgress(String code, long copiedBytes) {
        OfflineMoves.Move move = moves.moves.get(code);
        if (move == null) return;
        move.copiedBytes = copiedBytes;
        emitProgress(code, false);
    }

    /**
     * The switch point: writes the target's manifest from the work's current
     * manifest with every copied file's new path and document URI, then points
     * the index at the target. Returns false, changing nothing, when the move
     * was cancelled, a complete file was not copied, or the index could not
     * be written.
     */
    synchronized boolean switchMove(String code, Map<String, OfflineRoot.Entry> copied) {
        OfflineMoves.Move move = moves.moves.get(code);
        OfflineIndex.Work work = index.works.get(code);
        OfflineManifest current = manifest(code);
        if (!moveShouldContinue(code) || move == null || work == null || current == null || !work.location.equals(move.from)) return false;
        OfflineManifest moved = OfflineManifest.parse(current.toJson().toString());
        if (moved == null) return false;
        for (OfflineManifest.FileEntry entry : moved.files) {
            OfflineRoot.Entry stored = copied.get(entry.storedPath);
            if (stored != null) {
                entry.storedPath = stored.path.substring(code.length() + 1);
                entry.documentUri = stored.uri;
            } else if (entry.complete()) {
                return false;
            } else {
                entry.documentUri = null;
            }
            if (entry.parsedLyrics != null) {
                OfflineRoot.Entry parsed = copied.get(entry.parsedLyrics);
                if (parsed == null) {
                    entry.parsedLyrics = null;
                    entry.parsedLyricsUri = null;
                } else {
                    entry.parsedLyrics = parsed.path.substring(code.length() + 1);
                    entry.parsedLyricsUri = parsed.uri;
                }
            }
        }
        if (moved.cover != null) {
            OfflineRoot.Entry cover = copied.get(moved.cover);
            moved.cover = cover == null ? null : cover.path.substring(code.length() + 1);
            moved.coverUri = cover == null ? null : cover.uri;
        }
        try {
            writeManifest(rootFor(move.to), moved);
        } catch (IOException error) {
            return false;
        }
        // The index on disk is the switch point: from here the target is the live copy.
        String fromLocation = work.location;
        OfflineManifest fromManifest = manifests.get(code);
        work.location = move.to;
        manifests.put(code, moved);
        if (!writeIndex()) {
            // Nothing switched: the source stays live and the mover deletes the target copy with its manifest.
            work.location = fromLocation;
            if (fromManifest == null) manifests.remove(code);
            else manifests.put(code, fromManifest);
            return false;
        }
        availabilityCheckedAt.remove(move.to);
        move.phase = OfflineMoves.SWITCHED;
        move.error = null;
        saveMoves();
        return true;
    }

    /**
     * Ends a move after the switch. {@code sourceDeleted} says whether the old
     * copy is gone; a leftover is deleted at the next start.
     */
    synchronized void finishSwitchedMove(String code, boolean sourceDeleted) {
        if (activeMove != null && activeMove.code.equals(code)) activeMove = null;
        OfflineMoves.Move move = moves.moves.get(code);
        if (move == null || !OfflineMoves.SWITCHED.equals(move.phase)) return;
        if (sourceDeleted) {
            moves.moves.remove(code);
            releaseUnusedTree(move.from);
            saveIndex();
        }
        saveMoves();
        afterMove(code);
    }

    /**
     * Ends a move that stopped before the switch: cancelled, failed with
     * {@code error}, or, with neither, stopped by the scheduler to run again.
     * {@code rolledBack} says whether its partial copy in the target is gone.
     */
    synchronized void endMove(String code, String error, boolean rolledBack) {
        if (activeMove != null && activeMove.code.equals(code)) activeMove = null;
        OfflineMoves.Move move = moves.moves.get(code);
        if (move == null || OfflineMoves.SWITCHED.equals(move.phase)) return;
        if (OfflineMoves.CANCELLING.equals(move.phase)) {
            if (rolledBack) moves.moves.remove(code);
            else move.phase = OfflineMoves.DISCARD;
            releaseUnusedTree(move.to);
            saveIndex();
        } else if (error != null) {
            move.phase = OfflineMoves.FAILED;
            move.error = error;
            move.partial = !rolledBack;
            move.copiedBytes = 0;
        } else {
            // A copy left behind is the move's own; the next run deletes it first.
            move.phase = rolledBack ? OfflineMoves.QUEUED : OfflineMoves.COPYING;
            move.copiedBytes = 0;
        }
        saveMoves();
        afterMove(code);
    }

    private void afterMove(String code) {
        if (index.works.containsKey(code)) refreshAndEmit(code);
        // A work the move held may download again.
        if (hasRunnableJob()) host.schedule(wifiOnly, false);
    }

    /** Marks a location's works unavailable when the move's location went away. */
    synchronized boolean moveLocationsAvailable(String code) {
        OfflineMoves.Move move = moves.moves.get(code);
        if (move == null) return false;
        availabilityCheckedAt.remove(move.from);
        availabilityCheckedAt.remove(move.to);
        return available(move.from) && available(move.to);
    }

    /** A snapshot of one move's progress for the move notification. */
    synchronized JSONObject moveSnapshot(String code) {
        OfflineIndex.Work work = index == null ? null : index.works.get(code);
        OfflineMoves.Move move = moves.moves.get(code);
        if (work == null || move == null) return null;
        JSONObject result = new JSONObject();
        OfflineJson.put(result, "title", work.title);
        OfflineJson.put(result, "copiedBytes", move.copiedBytes);
        OfflineJson.put(result, "totalBytes", move.totalBytes);
        return result;
    }

    private void failMoveLocked(String code, OfflineMoves.Move move, String error) {
        move.phase = OfflineMoves.FAILED;
        move.error = error;
        move.copiedBytes = 0;
        saveMoves();
        emitProgress(code, true);
    }

    private boolean moveRunnable(String code, OfflineMoves.Move move) {
        if (!OfflineMoves.QUEUED.equals(move.phase) && !OfflineMoves.COPYING.equals(move.phase)) return false;
        OfflineIndex.Work work = index.works.get(code);
        return work != null && work.location.equals(move.from) && available(move.from) && available(move.to);
    }

    /** Whether a move holds the work's files, so its download waits. */
    private boolean movePending(String code) {
        OfflineMoves.Move move = moves.moves.get(code);
        return move != null && move.holdsWork();
    }

    /** Bytes still to copy into a location by moves that have not finished. */
    private long reservedFor(String locationId) {
        long total = 0;
        for (OfflineMoves.Move move : moves.moves.values()) {
            if (move.to.equals(locationId) && move.holdsWork()) total += Math.max(0, move.totalBytes - move.copiedBytes) + MOVE_METADATA_BYTES;
        }
        return total;
    }

    /** Whether a location already has an entry named after the work under its {@code Kikoto/} folder. */
    private boolean targetHolds(String locationId, String code) throws OfflineException {
        try {
            return rootFor(locationId).find("", code) != null;
        } catch (IOException error) {
            throw new OfflineException(OfflineException.LOCATION_UNAVAILABLE, "The target location cannot be read.");
        }
    }

    /**
     * Deletes a move's own copy of a work in its target when the location can
     * be reached; returns whether it is gone. Only a copy the move made, in a
     * folder that did not exist when the move was accepted, goes this way.
     */
    private boolean deleteWorkFolder(String locationId, String code) {
        if (index.location(locationId) == null && !OfflineIndex.PRIVATE.equals(locationId)) return true;
        availabilityCheckedAt.remove(locationId);
        if (!available(locationId)) return false;
        try {
            rootFor(locationId).delete(new OfflineRoot.Entry(code, null));
            return true;
        } catch (IOException error) {
            return false;
        }
    }

    /**
     * Deletes what a switched move left in its source when the location can be
     * reached; returns whether the app's files there are gone. Files the app
     * did not write stay.
     */
    private boolean deleteMovedSource(String locationId, String code) {
        if (index.location(locationId) == null && !OfflineIndex.PRIVATE.equals(locationId)) return true;
        availabilityCheckedAt.remove(locationId);
        if (!available(locationId)) return false;
        OfflineRoot root = rootFor(locationId);
        OfflineManifest own = readManifestFrom(root, code);
        try {
            // The source's own manifest names its files; failing that, the live copy names the same tree paths.
            if (own != null) deleteWorkFiles(root, code, own, true);
            else deleteWorkFiles(root, code, manifest(code), false);
            return true;
        } catch (IOException error) {
            return false;
        }
    }

    /**
     * Deletes what the app keeps for a work in {@code root}: the files its
     * manifest names with their partial downloads, and the names a work folder
     * reserves for the app (the manifest, the cover, {@code .kikoto/}).
     * Anything else in the folder is the user's and stays, and a folder goes
     * only once nothing is left in it. {@code useUris} says whether the
     * manifest's document URIs belong to {@code root}.
     */
    static void deleteWorkFiles(OfflineRoot root, String code, OfflineManifest manifest, boolean useUris) throws IOException {
        Set<String> folders = new TreeSet<>(OfflineLibrary::deepestFirst);
        folders.add(code);
        if (manifest != null) {
            for (OfflineManifest.FileEntry file : manifest.files) {
                deleteWorkFile(root, code, file.storedPath, useUris ? file.documentUri : null, folders);
                deleteWorkFile(root, code, file.storedPath + OfflinePaths.PART_SUFFIX, null, folders);
            }
        }
        List<String> names = root.list(code);
        if (names != null) {
            for (String name : names) {
                if (OfflinePaths.isReservedRootName(name)) root.delete(new OfflineRoot.Entry(code + "/" + name, null));
            }
        }
        for (String folder : folders) {
            List<String> left = root.list(folder);
            if (left != null && left.isEmpty()) root.delete(new OfflineRoot.Entry(folder, null));
        }
    }

    private static void deleteWorkFile(OfflineRoot root, String code, String relative, String uri, Set<String> folders) throws IOException {
        String path = code + "/" + relative;
        for (int slash = path.lastIndexOf('/'); slash > code.length(); slash = path.lastIndexOf('/', slash - 1)) {
            folders.add(path.substring(0, slash));
        }
        if (uri != null) {
            root.delete(root.entry(path, uri));
            return;
        }
        int slash = path.lastIndexOf('/');
        OfflineRoot.Entry found = root.find(path.substring(0, slash), path.substring(slash + 1));
        if (found != null) root.delete(found);
    }

    private static int deepestFirst(String left, String right) {
        int depth = Integer.compare(depthOf(right), depthOf(left));
        return depth != 0 ? depth : left.compareTo(right);
    }

    private static int depthOf(String path) {
        int depth = 0;
        for (int index = 0; index < path.length(); index++) {
            if (path.charAt(index) == '/') depth++;
        }
        return depth;
    }

    /**
     * Settles the moves a previous process left behind, before anything reads
     * a work: the index decides whether the switch happened. Before it, the
     * target holds only the move's partial copy, which is deleted, and the
     * move runs again; after it, the source is a leftover and is deleted.
     */
    private void recoverMoves() {
        if (moves.moves.isEmpty()) return;
        Set<String> touched = new HashSet<>();
        for (OfflineMoves.Move move : moves.moves.values()) {
            touched.add(move.from);
            touched.add(move.to);
        }
        for (Iterator<Map.Entry<String, OfflineMoves.Move>> entries = moves.moves.entrySet().iterator(); entries.hasNext(); ) {
            Map.Entry<String, OfflineMoves.Move> entry = entries.next();
            String code = entry.getKey();
            OfflineMoves.Move move = entry.getValue();
            OfflineIndex.Work work = index.works.get(code);
            boolean ownCopyInTarget = OfflineMoves.COPYING.equals(move.phase) ||
                OfflineMoves.CANCELLING.equals(move.phase) ||
                move.leavesPartial();
            if (work == null) {
                // The work was found nowhere: only a copy the move made can be in the target.
                if (!ownCopyInTarget || deleteWorkFolder(move.to, code)) entries.remove();
                else move.phase = OfflineMoves.DISCARD;
                continue;
            }
            if (work.location.equals(move.to)) {
                // The switch happened: the source is the leftover.
                if (deleteMovedSource(move.from, code)) entries.remove();
                else move.phase = OfflineMoves.SWITCHED;
                continue;
            }
            if (!work.location.equals(move.from)) {
                if (!ownCopyInTarget || deleteWorkFolder(move.to, code)) entries.remove();
                else move.phase = OfflineMoves.DISCARD;
                continue;
            }
            if (OfflineMoves.SWITCHED.equals(move.phase)) {
                // An index rebuilt from the old copy keeps it live: the new copy is the leftover.
                move.phase = OfflineMoves.DISCARD;
                ownCopyInTarget = true;
            }
            if (!ownCopyInTarget) continue;
            boolean deleted = deleteWorkFolder(move.to, code);
            if (OfflineMoves.COPYING.equals(move.phase)) {
                // Cut short by the process ending: it runs again from the start.
                if (deleted) move.phase = OfflineMoves.QUEUED;
                move.copiedBytes = 0;
            } else if (OfflineMoves.FAILED.equals(move.phase)) {
                if (deleted) move.partial = false;
            } else if (deleted) {
                entries.remove();
            } else {
                move.phase = OfflineMoves.DISCARD;
            }
        }
        saveMoves();
        // A folder a finished or abandoned move no longer needs gives up its grant.
        for (String locationId : touched) releaseUnusedTree(locationId);
    }

    /** The index id of a journal's location: the same id for app storage and the SD card, the folder with that URI otherwise. */
    private String journalLocation(String id, String uri) {
        if (uri == null) return index.location(id) == null || id.startsWith(OfflineIndex.TREE_PREFIX) ? null : id;
        OfflineIndex.Location location = index.treeByUri(uri);
        return location == null ? null : location.id;
    }

    static final class MoveJob {
        final String code;
        final OfflineRoot source;
        final OfflineRoot target;
        final OfflineManifest manifest;
        /** A move cut short earlier: whatever is in the target is its own partial copy. */
        final boolean resumed;

        MoveJob(String code, OfflineRoot source, OfflineRoot target, OfflineManifest manifest, boolean resumed) {
            this.code = code;
            this.source = source;
            this.target = target;
            this.manifest = manifest;
            this.resumed = resumed;
        }
    }

    private static final class ActiveMove {
        final String code;
        volatile boolean cancelled;
        volatile boolean stopped;

        ActiveMove(String code) {
            this.code = code;
        }
    }

    // ----- Playback lookups -----

    /** A complete downloaded file of a work, found by its exact tree path, or null. */
    synchronized Served file(String code, String treePath) {
        OfflineManifest manifest = playableManifest(code);
        if (manifest == null) return null;
        OfflineManifest.FileEntry entry = manifest.file(treePath);
        if (entry == null || !entry.complete()) return null;
        return served(code, entry.storedPath, entry.documentUri, entry.storedPath);
    }

    /** The server's parsed lyrics for a downloaded text file, or null. */
    synchronized Served lyrics(String code, String treePath) {
        OfflineManifest manifest = playableManifest(code);
        if (manifest == null) return null;
        OfflineManifest.FileEntry entry = manifest.file(treePath);
        if (entry == null || !entry.complete() || entry.parsedLyrics == null) return null;
        return served(code, entry.parsedLyrics, entry.parsedLyricsUri, "lyrics.json");
    }

    synchronized Served cover(String code) {
        OfflineManifest manifest = playableManifest(code);
        if (manifest == null || manifest.cover == null) return null;
        return served(code, manifest.cover, manifest.coverUri, manifest.cover);
    }

    private OfflineManifest playableManifest(String code) {
        load();
        OfflineIndex.Work work = index.works.get(code);
        if (work == null || !available(work.location)) return null;
        return manifest(code);
    }

    private Served served(String code, String storedPath, String uri, String name) {
        OfflineIndex.Work work = index.works.get(code);
        OfflineRoot root = rootFor(work.location);
        return new Served(root, root.entry(code + "/" + storedPath, uri), name);
    }

    static final class Served {
        final OfflineRoot root;
        final OfflineRoot.Entry entry;
        final String name;

        Served(OfflineRoot root, OfflineRoot.Entry entry, String name) {
            this.root = root;
            this.entry = entry;
            this.name = name;
        }
    }

    // ----- Downloader interface -----

    /** The next work to download, marked active, or null when nothing can run now. */
    synchronized Job nextJob() {
        load();
        if (active != null) return null;
        List<String> codes = new ArrayList<>(index.works.keySet());
        Collections.sort(codes, (left, right) -> {
            OfflineRecord a = record(left);
            OfflineRecord b = record(right);
            return Long.compare(a == null ? Long.MAX_VALUE : a.queuedAt, b == null ? Long.MAX_VALUE : b.queuedAt);
        });
        for (String code : codes) {
            if (!runnable(code)) continue;
            Job job = buildJob(code);
            if (job == null) continue;
            active = new Transfer(code);
            waitingNetwork.remove(code);
            refreshAndEmit(code);
            return job;
        }
        return null;
    }

    synchronized boolean hasRunnableJob() {
        load();
        for (String code : index.works.keySet()) {
            if (runnable(code)) return true;
        }
        return false;
    }

    /** Whether the active transfer of {@code code} may go on: not aborted, still owned and wanted. */
    synchronized boolean shouldContinue(String code) {
        if (active == null || !active.code.equals(code) || active.aborted) return false;
        OfflineRecord record = record(code);
        return !manualOffline && !movePending(code) && record != null && !record.paused && record.error == null &&
            ownerMatches(record.owner) && index.works.containsKey(code);
    }

    /** Cuts the running transfer, as when the scheduler stops the downloader. */
    synchronized void abortActive() {
        if (active != null) active.abort();
    }

    synchronized void attachConnection(String code, HttpURLConnection connection) {
        if (active != null && active.code.equals(code)) {
            active.connection = connection;
            if (active.aborted) connection.disconnect();
        } else {
            connection.disconnect();
        }
    }

    synchronized String[] credentialsFor(String code) {
        OfflineRecord record = record(code);
        if (record == null || !ownerMatches(record.owner)) return null;
        return host.credentials();
    }

    /** Records the length and version of the file the part holds bytes of, before any of them are written. */
    synchronized void recordRemoteFile(String code, String treePath, Long size, String version) {
        OfflineRecord record = record(code);
        OfflineRecord.JobFile job = record == null ? null : record.files.get(treePath);
        if (job == null) return;
        job.expectedSize = size;
        job.version = version;
        saveRecord(record);
    }

    synchronized void progress(String code, String treePath, long partBytes) {
        OfflineRecord record = record(code);
        OfflineRecord.JobFile job = record == null ? null : record.files.get(treePath);
        if (job == null) return;
        job.partBytes = partBytes;
        if (active != null && active.code.equals(code)) active.treePath = treePath;
        waitingNetwork.remove(code);
        emitProgress(code, false);
    }

    synchronized void completeFile(String code, String treePath, OfflineRoot.Entry stored, long size) {
        OfflineManifest manifest = manifest(code);
        OfflineRecord record = record(code);
        if (manifest == null || record == null) return;
        OfflineManifest.FileEntry entry = manifest.file(treePath);
        if (entry == null) return;
        entry.state = OfflineManifest.STATE_COMPLETE;
        entry.size = size;
        entry.storedPath = stored.path.substring(code.length() + 1);
        entry.documentUri = stored.uri;
        OfflineRecord.JobFile job = record.files.get(treePath);
        if (job != null) {
            job.partBytes = 0;
            job.error = null;
            job.source = null;
        }
        saveManifestQuietly(code, manifest);
        saveRecord(record);
        refreshAndEmit(code);
    }

    synchronized void failFile(String code, String treePath, String error) {
        OfflineManifest manifest = manifest(code);
        OfflineRecord record = record(code);
        if (manifest == null || record == null) return;
        OfflineManifest.FileEntry entry = manifest.file(treePath);
        if (entry == null) return;
        entry.state = OfflineManifest.STATE_FAILED;
        OfflineRecord.JobFile job = record.files.get(treePath);
        if (job != null) job.error = error;
        saveManifestQuietly(code, manifest);
        saveRecord(record);
        refreshAndEmit(code);
    }

    synchronized void completeParsedLyrics(String code, String treePath, OfflineRoot.Entry stored) {
        OfflineManifest manifest = manifest(code);
        OfflineRecord record = record(code);
        if (manifest == null || record == null) return;
        OfflineManifest.FileEntry entry = manifest.file(treePath);
        OfflineRecord.JobFile job = record.files.get(treePath);
        if (entry == null || job == null) return;
        if (stored != null) {
            entry.parsedLyrics = stored.path.substring(code.length() + 1);
            entry.parsedLyricsUri = stored.uri;
            saveManifestQuietly(code, manifest);
        }
        job.parsedDone = true;
        job.parsedSource = null;
        saveRecord(record);
    }

    synchronized void completeCover(String code, OfflineRoot.Entry stored) {
        OfflineManifest manifest = manifest(code);
        OfflineRecord record = record(code);
        if (manifest == null || record == null) return;
        if (stored != null) {
            manifest.cover = stored.path.substring(code.length() + 1);
            manifest.coverUri = stored.uri;
            saveManifestQuietly(code, manifest);
        }
        record.coverDone = true;
        saveRecord(record);
        refreshAndEmit(code);
    }

    /** Stops the work until the user resumes it, with a contract error code. */
    synchronized void failWork(String code, String error) {
        OfflineRecord record = record(code);
        if (record == null) return;
        record.error = error;
        saveRecord(record);
        refreshAndEmit(code);
    }

    synchronized void waitForNetwork(String code) {
        waitingNetwork.add(code);
        refreshAndEmit(code);
    }

    /** Ends the active transfer of {@code code}. */
    synchronized void finishJob(String code) {
        if (active != null && active.code.equals(code)) active = null;
        OfflineRecord record = record(code);
        if (record != null) saveRecord(record);
        if (index != null && index.works.containsKey(code)) refreshAndEmit(code);
    }

    /** Marks a location's works unavailable when the location went away during a transfer. */
    synchronized boolean checkLocation(String code) {
        OfflineIndex.Work work = index == null ? null : index.works.get(code);
        if (work == null) return false;
        availabilityCheckedAt.remove(work.location);
        return available(work.location);
    }

    static final class Job {
        final String code;
        final OfflineRoot root;
        final String coverSource;
        final List<Item> items;

        Job(String code, OfflineRoot root, String coverSource, List<Item> items) {
            this.code = code;
            this.root = root;
            this.coverSource = coverSource;
            this.items = items;
        }
    }

    static final class Item {
        final String treePath;
        final String storedPath;
        final boolean complete;
        final String source;
        final Long expectedSize;
        final String version;
        final String parsedSource;
        final String parsedPath;

        Item(String treePath, String storedPath, boolean complete, String source, Long expectedSize, String version, String parsedSource, String parsedPath) {
            this.treePath = treePath;
            this.storedPath = storedPath;
            this.complete = complete;
            this.source = source;
            this.expectedSize = expectedSize;
            this.version = version;
            this.parsedSource = parsedSource;
            this.parsedPath = parsedPath;
        }
    }

    private static final class Transfer {
        final String code;
        volatile HttpURLConnection connection;
        volatile boolean aborted;
        String treePath;

        Transfer(String code) {
            this.code = code;
        }

        void abort() {
            aborted = true;
            HttpURLConnection current = connection;
            if (current != null) current.disconnect();
        }
    }

    private Job buildJob(String code) {
        OfflineManifest manifest = manifest(code);
        OfflineRecord record = record(code);
        if (manifest == null || record == null) return null;
        List<Item> items = new ArrayList<>();
        int nextLyrics = manifest.nextParsedLyricsNumber();
        for (OfflineManifest.FileEntry entry : manifest.files) {
            OfflineRecord.JobFile job = record.files.get(entry.treePath);
            if (job == null) continue;
            boolean needsFile = !entry.complete() && OfflineManifest.STATE_PENDING.equals(entry.state) && job.source != null;
            boolean parsedPending = job.parsedSource != null && !job.parsedDone;
            if (!needsFile && !(entry.complete() && parsedPending)) continue;
            String parsedPath = null;
            if (parsedPending) {
                // Each pending file gets its own number before any of them is written.
                parsedPath = entry.parsedLyrics != null ? entry.parsedLyrics : OfflineManifest.parsedLyricsPath(nextLyrics++);
            }
            items.add(new Item(entry.treePath, entry.storedPath, entry.complete(), job.source, job.expectedSize, job.version, job.parsedSource, parsedPath));
        }
        String coverSource = record.coverDone ? null : record.coverSource;
        if (items.isEmpty() && coverSource == null) return null;
        return new Job(code, rootFor(index.works.get(code).location), coverSource, items);
    }

    private boolean runnable(String code) {
        OfflineIndex.Work work = index.works.get(code);
        OfflineRecord record = record(code);
        if (work == null || record == null || record.paused || record.error != null) return false;
        if (manualOffline || movePending(code)) return false;
        if (!ownerMatches(record.owner) || !available(work.location)) return false;
        return hasPendingWork(code, record);
    }

    private boolean hasPendingWork(String code, OfflineRecord record) {
        OfflineManifest manifest = manifest(code);
        if (manifest == null) return false;
        if (!record.coverDone && record.coverSource != null) return true;
        for (OfflineManifest.FileEntry entry : manifest.files) {
            OfflineRecord.JobFile job = record.files.get(entry.treePath);
            if (job == null) continue;
            if (!entry.complete() && OfflineManifest.STATE_PENDING.equals(entry.state) && job.source != null) return true;
            if (job.parsedSource != null && !job.parsedDone && entry.complete()) return true;
        }
        return false;
    }

    private boolean ownerMatches(OfflineRecord.Owner jobOwner) {
        if (owner == null || jobOwner == null || !owner.equals(jobOwner)) return false;
        String[] credentials = host.credentials();
        return credentials != null &&
            OfflineRecord.normalizeServer(credentials[0]).equals(owner.serverUrl) &&
            credentials[1] != null &&
            !credentials[1].trim().isEmpty();
    }

    // ----- Summaries and states -----

    private JSONObject summary(String code) {
        OfflineIndex.Work work = index.works.get(code);
        refreshIndexWork(code);
        String[] state = state(code);
        JSONObject summary = new JSONObject();
        OfflineJson.put(summary, "primaryCode", code);
        OfflineJson.put(summary, "title", work.title);
        OfflineJson.put(summary, "circle", work.circle);
        OfflineIndex.Location location = index.location(work.location);
        OfflineJson.put(summary, "location", location == null ? privateLocation().toContract() : location.toContract());
        OfflineJson.put(summary, "state", state[0]);
        OfflineJson.put(summary, "error", state[1]);
        OfflineJson.put(summary, "downloadedBytes", work.bytes);
        OfflineJson.put(summary, "totalBytes", work.totalBytes);
        OfflineJson.put(summary, "fileCount", work.fileCount);
        OfflineJson.put(summary, "completeFileCount", work.completeFileCount);
        OfflineJson.put(summary, "hasCover", work.hasCover);
        OfflineJson.put(summary, "downloadedAt", work.downloadedAt);
        OfflineJson.put(summary, "serverUnavailable", work.serverUnavailable);
        OfflineJson.put(summary, "move", moveContract(code));
        return summary;
    }

    /** The contract's {@code OfflineMove} for a work's unfinished move, or null. */
    private JSONObject moveContract(String code) {
        OfflineMoves.Move move = moves.moves.get(code);
        if (move == null || !move.visible()) return null;
        OfflineIndex.Location target = index.location(move.to);
        if (target == null) return null;
        JSONObject json = new JSONObject();
        OfflineJson.put(json, "location", target.toContract());
        String state = OfflineMoves.FAILED.equals(move.phase)
            ? MOVE_FAILED
            : OfflineMoves.QUEUED.equals(move.phase) ? MOVE_QUEUED : MOVE_MOVING;
        OfflineJson.put(json, "state", state);
        OfflineJson.put(json, "copiedBytes", move.copiedBytes);
        OfflineJson.put(json, "totalBytes", move.totalBytes);
        OfflineJson.put(json, "error", move.error);
        return json;
    }

    /** The work's contract state and error code. */
    private String[] state(String code) {
        OfflineIndex.Work work = index.works.get(code);
        if (!available(work.location)) return new String[] {STATE_LOCATION_UNAVAILABLE, OfflineException.LOCATION_UNAVAILABLE};
        OfflineRecord record = record(code);
        OfflineManifest manifest = manifest(code);
        boolean pending = record != null && hasPendingWork(code, record);
        if (manifest != null && manifest.allComplete() && !pending) return new String[] {STATE_COMPLETE, null};
        if (record == null || manifest == null) return new String[] {STATE_FAILED, null};
        if (record.paused) return new String[] {STATE_PAUSED, null};
        if (record.error != null) {
            String stateName = OfflineException.NEEDS_LOGIN.equals(record.error) ? STATE_NEEDS_LOGIN : STATE_FAILED;
            return new String[] {stateName, record.error};
        }
        if (pending && manualOffline) return new String[] {STATE_OFFLINE_MODE, null};
        if (pending && !ownerMatches(record.owner)) return new String[] {STATE_NEEDS_LOGIN, OfflineException.NEEDS_LOGIN};
        if (active != null && active.code.equals(code)) return new String[] {STATE_DOWNLOADING, null};
        if (!pending) return new String[] {STATE_FAILED, firstFileError(manifest, record)};
        if (waitingNetwork.contains(code) || !host.networkReady(wifiOnly)) return new String[] {STATE_WAITING_NETWORK, null};
        return new String[] {STATE_QUEUED, null};
    }

    private static String firstFileError(OfflineManifest manifest, OfflineRecord record) {
        for (OfflineManifest.FileEntry entry : manifest.files) {
            if (!OfflineManifest.STATE_FAILED.equals(entry.state)) continue;
            OfflineRecord.JobFile job = record.files.get(entry.treePath);
            return job != null && job.error != null ? job.error : null;
        }
        return null;
    }

    /** Copies the manifest and record into the index's cached summary. */
    private void refreshIndexWork(String code) {
        OfflineIndex.Work work = index.works.get(code);
        OfflineManifest manifest = manifest(code);
        if (work == null || manifest == null) return;
        OfflineRecord record = record(code);
        work.title = OfflineJson.string(manifest.work, "title", "");
        work.circle = OfflineJson.string(manifest.work, "circle", "");
        work.fileCount = manifest.files.size();
        work.completeFileCount = manifest.completeCount();
        work.hasCover = manifest.cover != null;
        work.downloadedAt = manifest.downloadedAt;
        long bytes = 0;
        Long total = 0L;
        for (OfflineManifest.FileEntry entry : manifest.files) {
            OfflineRecord.JobFile job = record == null ? null : record.files.get(entry.treePath);
            if (entry.complete()) {
                long size = entry.size == null ? 0 : entry.size;
                bytes += size;
                if (total != null) total += size;
                continue;
            }
            if (job != null) bytes += job.partBytes;
            Long expected = job != null && job.expectedSize != null ? job.expectedSize : entry.size;
            if (expected == null) total = null;
            else if (total != null) total += expected;
        }
        work.bytes = bytes;
        work.totalBytes = total;
    }

    private void refreshAndEmit(String code) {
        if (index == null || !index.works.containsKey(code)) return;
        refreshIndexWork(code);
        String previous = index.works.get(code).state;
        String next = state(code)[0];
        index.works.get(code).state = next;
        if (!next.equals(previous)) saveIndex();
        emitProgress(code, true);
    }

    private void emitAllIncomplete() {
        for (String code : index.works.keySet()) {
            if (!STATE_COMPLETE.equals(state(code)[0])) emitProgress(code, true);
        }
    }

    private void emitProgress(String code, boolean force) {
        long now = System.currentTimeMillis();
        Long last = lastProgressAt.get(code);
        if (!force && last != null && now - last < PROGRESS_INTERVAL_MS) return;
        lastProgressAt.put(code, now);
        OfflineIndex.Work work = index.works.get(code);
        if (work == null) return;
        refreshIndexWork(code);
        String[] state = state(code);
        JSONObject event = new JSONObject();
        OfflineJson.put(event, "primaryCode", code);
        OfflineJson.put(event, "state", state[0]);
        OfflineJson.put(event, "downloadedBytes", work.bytes);
        OfflineJson.put(event, "totalBytes", work.totalBytes);
        OfflineJson.put(event, "currentTreePath", active != null && active.code.equals(code) ? active.treePath : null);
        OfflineJson.put(event, "error", state[1]);
        OfflineJson.put(event, "move", moveContract(code));
        host.emit(EVENT_PROGRESS, event);
    }

    /** A snapshot of one work's progress for the download notification. */
    synchronized JSONObject progressSnapshot(String code) {
        if (index == null || !index.works.containsKey(code)) return null;
        refreshIndexWork(code);
        OfflineIndex.Work work = index.works.get(code);
        JSONObject result = new JSONObject();
        OfflineJson.put(result, "title", work.title);
        OfflineJson.put(result, "downloadedBytes", work.bytes);
        OfflineJson.put(result, "totalBytes", work.totalBytes);
        return result;
    }

    // ----- Loading, scanning, and saving -----

    private void load() {
        if (loaded) return;
        loaded = true;
        JSONObject settings = OfflineMetadataFiles.readPrivate(new File(directory, SETTINGS_FILE), OfflineJson::parseObject);
        if (settings != null) {
            String stored = OfflineJson.string(settings, "location");
            if (settings.has("locationChosen")) {
                currentLocation = OfflineJson.bool(settings, "locationChosen", false) ? stored : null;
            } else {
                // Settings from before the choice was asked for: app storage was only the silent default.
                currentLocation = OfflineIndex.PRIVATE.equals(stored) ? null : stored;
            }
            hideFromMedia = OfflineJson.bool(settings, "hideFromMedia", true);
            wifiOnly = OfflineJson.bool(settings, "wifiOnly", true);
            manualOffline = OfflineJson.bool(settings, "manualOffline", false);
            readLocal = OfflineJson.bool(settings, "readLocal", true);
            owner = OfflineRecord.Owner.parse(OfflineJson.object(settings, "owner"));
            notificationsRequested = OfflineJson.bool(settings, "notificationsRequested", false);
        }
        OfflineMoves storedMoves = OfflineMetadataFiles.readPrivate(new File(directory, MOVES_FILE), OfflineMoves::parse);
        if (storedMoves != null) moves = storedMoves;
        index = OfflineMetadataFiles.readPrivate(new File(directory, INDEX_FILE), OfflineIndex::parse);
        boolean rebuild = index == null;
        if (rebuild) {
            index = new OfflineIndex();
            if (host.sdcardRoot() != null) index.locations.add(new OfflineIndex.Location(OfflineIndex.SDCARD, null, null));
            for (String[] tree : host.grantedTrees()) {
                if (index.treeByUri(tree[0]) == null) {
                    index.locations.add(new OfflineIndex.Location(index.nextTreeId(), tree[0], tree[1]));
                }
            }
        }
        if (index.location(OfflineIndex.PRIVATE) == null) index.locations.add(0, privateLocation());
        // A chosen location the index no longer knows is no choice at all.
        if (currentLocation != null && index.location(currentLocation) == null) currentLocation = null;
        for (OfflineIndex.Location location : new ArrayList<>(index.locations)) scan(location.id);
        // A rebuilt index numbers folders afresh, so a move finds its folders by URI; one it cannot find is dropped.
        moves.moves.values().removeIf(move -> {
            move.from = journalLocation(move.from, move.fromUri);
            move.to = journalLocation(move.to, move.toUri);
            return move.from == null || move.to == null || move.from.equals(move.to);
        });
        recoverMoves();
        for (String code : index.works.keySet()) {
            OfflineRecord record = record(code);
            if (record != null) queueSequence = Math.max(queueSequence, record.queuedAt);
        }
        for (OfflineMoves.Move move : moves.moves.values()) queueSequence = Math.max(queueSequence, move.queuedAt);
        saveIndex();
    }

    /**
     * Brings the index in line with one available location: adds works whose
     * manifest it finds and drops works whose folder is gone. A location that
     * cannot be seen is left as it is.
     */
    private void scan(String locationId) {
        if (!available(locationId)) return;
        settleRemovals(locationId);
        OfflineRoot root = rootFor(locationId);
        List<String> folders;
        try {
            folders = root.listFolders();
        } catch (IOException error) {
            return;
        }
        Set<String> present = new LinkedHashSet<>(folders);
        for (String code : present) {
            if (!OfflinePaths.isWorkCode(code) || index.works.containsKey(code) || index.removalPending(locationId, code)) continue;
            OfflineManifest manifest = readManifestFrom(root, code);
            if (manifest == null) continue;
            manifests.put(code, manifest);
            index.works.put(code, new OfflineIndex.Work(locationId));
            refreshIndexWork(code);
        }
        Iterator<Map.Entry<String, OfflineIndex.Work>> works = index.works.entrySet().iterator();
        while (works.hasNext()) {
            Map.Entry<String, OfflineIndex.Work> entry = works.next();
            if (!entry.getValue().location.equals(locationId) || present.contains(entry.getKey())) continue;
            try {
                if (root.find("", entry.getKey()) != null) continue;
            } catch (IOException error) {
                continue;
            }
            manifests.remove(entry.getKey());
            records.remove(entry.getKey());
            File recordFile = recordFile(entry.getKey());
            recordFile.delete();
            works.remove();
        }
    }

    private static void deletePart(OfflineRoot root, String code, String storedPath) throws IOException {
        String path = code + "/" + storedPath + OfflinePaths.PART_SUFFIX;
        int slash = path.lastIndexOf('/');
        OfflineRoot.Entry part = root.find(path.substring(0, slash), path.substring(slash + 1));
        if (part != null) root.delete(part);
    }

    /**
     * Deletes the files of works removed while {@code locationId} was out of
     * reach, when it can be reached now. A work whose files cannot be deleted
     * yet stays pending.
     */
    private void settleRemovals(String locationId) {
        Set<String> codes = index.removals.get(locationId);
        if (codes == null || !available(locationId)) return;
        OfflineRoot root = rootFor(locationId);
        boolean changed = false;
        for (Iterator<String> pending = codes.iterator(); pending.hasNext(); ) {
            String code = pending.next();
            try {
                deleteWorkFiles(root, code, readManifestFrom(root, code), true);
                pending.remove();
                changed = true;
            } catch (IOException error) {
                // Tried again at the next scan of the location.
            }
        }
        if (codes.isEmpty()) index.removals.remove(locationId);
        if (changed) saveIndex();
    }

    private OfflineManifest readManifestFrom(OfflineRoot root, String code) {
        try {
            OfflineManifest manifest = OfflineMetadataFiles.read(root, code, OfflinePaths.MANIFEST, OfflineManifest::parse);
            return manifest != null && manifest.primaryCode.equals(code) ? manifest : null;
        } catch (IOException error) {
            return null;
        }
    }

    private OfflineManifest manifest(String code) {
        OfflineManifest cached = manifests.get(code);
        if (cached != null) return cached;
        OfflineIndex.Work work = index.works.get(code);
        if (work == null || !available(work.location)) return null;
        OfflineManifest manifest = readManifestFrom(rootFor(work.location), code);
        if (manifest != null) manifests.put(code, manifest);
        return manifest;
    }

    private void writeManifest(OfflineRoot root, OfflineManifest manifest) throws IOException {
        OfflineMetadataFiles.write(root, manifest.primaryCode, OfflinePaths.MANIFEST, manifest.toJson().toString());
    }

    private void saveManifestQuietly(String code, OfflineManifest manifest) {
        OfflineIndex.Work work = index.works.get(code);
        if (work == null) return;
        try {
            writeManifest(rootFor(work.location), manifest);
        } catch (IOException error) {
            markUnavailableIfGone(work.location);
        }
    }

    private OfflineRecord record(String code) {
        OfflineRecord cached = records.get(code);
        if (cached != null) return cached;
        OfflineRecord record = loadRecordFile(code);
        if (record != null) records.put(code, record);
        return record;
    }

    private OfflineRecord loadRecordFile(String code) {
        OfflineRecord record = OfflineMetadataFiles.readPrivate(recordFile(code), OfflineRecord::parse);
        return record != null && record.primaryCode.equals(code) ? record : null;
    }

    private List<OfflineRecord> allRecords() {
        List<OfflineRecord> result = new ArrayList<>();
        for (String code : index.works.keySet()) {
            OfflineRecord record = record(code);
            if (record != null) result.add(record);
        }
        return result;
    }

    private OfflineRecord requireRecord(String code) throws OfflineException {
        load();
        if (!index.works.containsKey(code)) throw invalid("Unknown work.");
        OfflineRecord record = record(code);
        if (record == null) throw invalid("The work has no download to change.");
        return record;
    }

    private void saveRecord(OfflineRecord record) {
        try {
            OfflineMetadataFiles.writePrivate(recordFile(record.primaryCode), record.toJson().toString());
        } catch (IOException ignored) {
            // The in-memory record stays current; the next change tries again.
        }
    }

    private void saveIndex() {
        // A lost index is rebuilt from the manifests.
        writeIndex();
    }

    /** Writes the index and says whether it is on disk: a move's switch counts only then. */
    private boolean writeIndex() {
        try {
            OfflineMetadataFiles.writePrivate(new File(directory, INDEX_FILE), index.toJson().toString());
            return true;
        } catch (IOException error) {
            return false;
        }
    }

    private void saveSettings() {
        JSONObject settings = new JSONObject();
        OfflineJson.put(settings, "location", currentLocation);
        OfflineJson.put(settings, "locationChosen", currentLocation != null);
        OfflineJson.put(settings, "hideFromMedia", hideFromMedia);
        OfflineJson.put(settings, "wifiOnly", wifiOnly);
        OfflineJson.put(settings, "manualOffline", manualOffline);
        OfflineJson.put(settings, "readLocal", readLocal);
        OfflineJson.put(settings, "owner", owner == null ? null : owner.toJson());
        OfflineJson.put(settings, "notificationsRequested", notificationsRequested);
        try {
            OfflineMetadataFiles.writePrivate(new File(directory, SETTINGS_FILE), settings.toString());
        } catch (IOException ignored) {
            // Settings stay in memory for this process.
        }
    }

    private void saveMoves() {
        try {
            OfflineMetadataFiles.writePrivate(new File(directory, MOVES_FILE), moves.toJson().toString());
        } catch (IOException ignored) {
            // The journal stays in memory; the next change tries again.
        }
    }

    private File recordFile(String code) {
        return new File(new File(directory, WORKS_DIR), code + ".json");
    }

    private long nextQueueSequence() {
        queueSequence = Math.max(queueSequence + 1, System.currentTimeMillis());
        return queueSequence;
    }

    // ----- Location helpers -----

    private OfflineIndex.Location privateLocation() {
        return new OfflineIndex.Location(OfflineIndex.PRIVATE, null, null);
    }

    /**
     * Whether a location must keep its folder grant: it is where new
     * downloads go, it holds a download, or an unfinished move reads from it
     * or writes to it.
     */
    private boolean locationInUse(String locationId) {
        if (locationId.equals(currentLocation) || index.hasWorksIn(locationId)) return true;
        // A folder keeps its grant until the files of a work removed while it was gone are deleted.
        if (index.removals.containsKey(locationId)) return true;
        for (OfflineMoves.Move move : moves.moves.values()) {
            if (move.to.equals(locationId) && (move.visible() || move.leavesPartial())) return true;
            if (move.from.equals(locationId) && (move.holdsWork() || OfflineMoves.SWITCHED.equals(move.phase))) return true;
        }
        return false;
    }

    private boolean rootIsTree(String locationId) {
        return locationId.startsWith(OfflineIndex.TREE_PREFIX);
    }

    private OfflineRoot rootFor(String locationId) {
        if (OfflineIndex.PRIVATE.equals(locationId)) return host.privateRoot();
        if (OfflineIndex.SDCARD.equals(locationId)) return host.sdcardRoot();
        OfflineIndex.Location location = index.location(locationId);
        return location == null || location.uri == null ? null : host.treeRoot(location.uri);
    }

    /** Whether a location is usable now; a change to unavailable is announced once. */
    private boolean available(String locationId) {
        long now = System.currentTimeMillis();
        Long checkedAt = availabilityCheckedAt.get(locationId);
        Boolean cached = availability.get(locationId);
        if (cached != null && checkedAt != null && now - checkedAt < AVAILABILITY_TTL_MS) return cached;
        OfflineRoot root = rootFor(locationId);
        boolean next = root != null && (!rootIsTree(locationId) || host.treePermitted(index.location(locationId).uri)) && root.available();
        availability.put(locationId, next);
        availabilityCheckedAt.put(locationId, now);
        if (cached != null && cached && !next) announceUnavailable(locationId);
        return next;
    }

    private void markUnavailableIfGone(String locationId) {
        availabilityCheckedAt.remove(locationId);
        available(locationId);
    }

    private void announceUnavailable(String locationId) {
        OfflineIndex.Location location = index.location(locationId);
        if (location == null) return;
        if (active != null) {
            OfflineIndex.Work work = index.works.get(active.code);
            if (work != null && work.location.equals(locationId)) active.abort();
        }
        JSONObject event = new JSONObject();
        OfflineJson.put(event, "location", location.toContract());
        host.emit(EVENT_LOCATION_UNAVAILABLE, event);
    }

    /** Lets go of a custom folder's grant once nothing uses it, as {@link #locationInUse} decides. */
    private void releaseUnusedTree(String locationId) {
        OfflineIndex.Location location = index.location(locationId);
        if (location == null || !location.isTree()) return;
        if (locationInUse(locationId)) return;
        index.locations.remove(location);
        availability.remove(locationId);
        availabilityCheckedAt.remove(locationId);
        host.releaseTree(location.uri);
    }

    /** Writes or removes {@code Kikoto/.nomedia} in a custom folder to follow the setting. */
    private void applyNoMedia(OfflineRoot root) {
        if (root == null) return;
        try {
            OfflineRoot.Entry existing = root.find("", OfflinePaths.NO_MEDIA);
            if (hideFromMedia && existing == null) root.createFile("", OfflinePaths.NO_MEDIA);
            if (!hideFromMedia && existing != null) root.delete(existing);
        } catch (IOException ignored) {
            // The media scanner setting is best effort; downloads continue.
        }
    }

    // ----- Request parsing -----

    private static final class FileRequest {
        String treePath;
        String kind;
        Long size;
        String source;
        String parsedLyrics;
        List<String> lyrics;
    }

    private static List<FileRequest> parseFiles(JSONArray array) throws OfflineException {
        if (array == null || array.length() == 0) throw invalid("A download needs at least one file.");
        List<FileRequest> result = new ArrayList<>();
        Set<String> seen = new HashSet<>();
        for (int index = 0; index < array.length(); index++) {
            JSONObject json = array.optJSONObject(index);
            if (json == null) throw invalid("Invalid file request.");
            FileRequest file = new FileRequest();
            file.treePath = OfflineJson.string(json, "treePath");
            file.kind = OfflineJson.string(json, "kind");
            file.source = OfflineJson.string(json, "source");
            if (!OfflinePaths.isTreePath(file.treePath) || !seen.add(file.treePath)) throw invalid("Invalid tree path.");
            if (!OfflineManifest.isKind(file.kind)) throw invalid("Invalid file kind.");
            if (!OfflinePaths.isDownloadSource(file.source)) throw invalid("Invalid file route.");
            if (json.has("size") && !json.isNull("size")) {
                Long size = OfflineJson.integer(json, "size");
                if (size == null || size < 0) throw invalid("Invalid file size.");
                file.size = size;
            }
            if (json.has("parsedLyrics") && !json.isNull("parsedLyrics")) {
                file.parsedLyrics = OfflineJson.string(json, "parsedLyrics");
                if (!OfflinePaths.isLyricsSource(file.parsedLyrics)) throw invalid("Invalid lyrics route.");
            }
            if (json.has("lyrics") && !json.isNull("lyrics")) {
                file.lyrics = OfflineJson.strings(json, "lyrics");
                if (file.lyrics == null) throw invalid("Invalid lyrics order.");
                for (String path : file.lyrics) {
                    if (!OfflinePaths.isTreePath(path)) throw invalid("Invalid lyrics order.");
                }
            }
            result.add(file);
        }
        return result;
    }

    private static JSONObject normalizeWorkInfo(JSONObject json) throws OfflineException {
        if (json == null) throw invalid("Missing work details.");
        String title = OfflineJson.string(json, "title");
        if (title == null) throw invalid("Missing work title.");
        JSONObject result = new JSONObject();
        OfflineJson.put(result, "title", title);
        OfflineJson.put(result, "circle", OfflineJson.string(json, "circle", ""));
        List<String> voiceActors = OfflineJson.strings(json, "voiceActors");
        List<String> tags = OfflineJson.strings(json, "tags");
        if ((json.has("voiceActors") && !json.isNull("voiceActors") && voiceActors == null) ||
            (json.has("tags") && !json.isNull("tags") && tags == null)) {
            throw invalid("Invalid work details.");
        }
        OfflineJson.put(result, "voiceActors", OfflineJson.toArray(voiceActors));
        OfflineJson.put(result, "tags", OfflineJson.toArray(tags));
        OfflineJson.put(result, "releaseDate", OfflineJson.string(json, "releaseDate"));
        OfflineJson.put(result, "ageRating", OfflineJson.string(json, "ageRating", ""));
        OfflineJson.put(result, "durationSeconds", OfflineJson.number(json, "durationSeconds"));
        OfflineJson.put(result, "description", OfflineJson.string(json, "description", ""));
        return result;
    }

    private static JSONObject normalizeMapping(JSONObject json) throws OfflineException {
        if (json == null) throw invalid("Missing server mapping.");
        String serverUrl = OfflineJson.string(json, "serverUrl");
        Long workId = OfflineJson.integer(json, "workId");
        Long mediaWorkId = OfflineJson.integer(json, "mediaWorkId");
        JSONObject files = OfflineJson.object(json, "files");
        if (serverUrl == null || serverUrl.trim().isEmpty() || workId == null || mediaWorkId == null || files == null) {
            throw invalid("Invalid server mapping.");
        }
        JSONObject normalizedFiles = new JSONObject();
        Iterator<String> keys = files.keys();
        while (keys.hasNext()) {
            String treePath = keys.next();
            JSONObject ids = OfflineJson.object(files, treePath);
            Long mediaItemId = OfflineJson.integer(ids, "mediaItemId");
            Long locationId = OfflineJson.integer(ids, "locationId");
            if (!OfflinePaths.isTreePath(treePath) || mediaItemId == null || locationId == null) throw invalid("Invalid file mapping.");
            JSONObject value = new JSONObject();
            OfflineJson.put(value, "mediaItemId", mediaItemId);
            OfflineJson.put(value, "locationId", locationId);
            OfflineJson.put(normalizedFiles, treePath, value);
        }
        JSONObject result = new JSONObject();
        OfflineJson.put(result, "serverUrl", OfflineRecord.normalizeServer(serverUrl));
        OfflineJson.put(result, "workId", workId);
        OfflineJson.put(result, "mediaWorkId", mediaWorkId);
        OfflineJson.put(result, "files", normalizedFiles);
        return result;
    }

    private JSONObject fallbackWorkInfo(String code) {
        OfflineIndex.Work work = index.works.get(code);
        JSONObject result = new JSONObject();
        OfflineJson.put(result, "title", work.title);
        OfflineJson.put(result, "circle", work.circle);
        OfflineJson.put(result, "voiceActors", new JSONArray());
        OfflineJson.put(result, "tags", new JSONArray());
        OfflineJson.put(result, "releaseDate", null);
        OfflineJson.put(result, "ageRating", "");
        OfflineJson.put(result, "durationSeconds", null);
        OfflineJson.put(result, "description", "");
        return result;
    }

    private static OfflineException invalid(String message) {
        return new OfflineException(OfflineException.INVALID_REQUEST, message);
    }
}
