package com.yexca.kikoto;

import org.json.JSONObject;

import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.Objects;

/**
 * The private {@code offline/works/<code>.json} in app storage: who started
 * the download, the server id mappings, the work detail snapshot, and what is
 * left to download. None of this goes into the public manifest.
 */
final class OfflineRecord {
    final String primaryCode;
    Owner owner;
    Object detail;
    JSONObject servers = new JSONObject();
    boolean paused;
    long queuedAt;
    /** A work-level error that stops the download until the user resumes it. */
    String error;
    String coverSource;
    boolean coverDone;
    final Map<String, JobFile> files = new LinkedHashMap<>();

    OfflineRecord(String primaryCode) {
        this.primaryCode = primaryCode;
    }

    JSONObject toJson() {
        JSONObject json = new JSONObject();
        OfflineJson.put(json, "primaryCode", primaryCode);
        OfflineJson.put(json, "owner", owner == null ? null : owner.toJson());
        OfflineJson.put(json, "detail", detail == null ? JSONObject.NULL : detail);
        OfflineJson.put(json, "servers", servers);
        JSONObject job = new JSONObject();
        OfflineJson.put(job, "paused", paused);
        OfflineJson.put(job, "queuedAt", queuedAt);
        OfflineJson.put(job, "error", error);
        OfflineJson.put(job, "cover", coverSource);
        OfflineJson.put(job, "coverDone", coverDone);
        JSONObject fileJson = new JSONObject();
        for (Map.Entry<String, JobFile> entry : files.entrySet()) {
            OfflineJson.put(fileJson, entry.getKey(), entry.getValue().toJson());
        }
        OfflineJson.put(job, "files", fileJson);
        OfflineJson.put(json, "job", job);
        return json;
    }

    static OfflineRecord parse(String text) {
        JSONObject json = OfflineJson.parseObject(text);
        if (json == null) return null;
        String code = OfflineJson.string(json, "primaryCode");
        if (!OfflinePaths.isWorkCode(code)) return null;
        OfflineRecord record = new OfflineRecord(code);
        record.owner = Owner.parse(OfflineJson.object(json, "owner"));
        Object detail = json.opt("detail");
        record.detail = detail == null || detail == JSONObject.NULL ? null : detail;
        JSONObject servers = OfflineJson.object(json, "servers");
        if (servers != null) record.servers = servers;
        JSONObject job = OfflineJson.object(json, "job");
        if (job != null) {
            record.paused = OfflineJson.bool(job, "paused", false);
            Long queuedAt = OfflineJson.integer(job, "queuedAt");
            record.queuedAt = queuedAt == null ? 0 : queuedAt;
            record.error = OfflineJson.string(job, "error");
            String cover = OfflineJson.string(job, "cover");
            record.coverSource = OfflinePaths.isCoverSource(cover) ? cover : null;
            record.coverDone = OfflineJson.bool(job, "coverDone", false);
            JSONObject fileJson = OfflineJson.object(job, "files");
            if (fileJson != null) {
                Iterator<String> keys = fileJson.keys();
                while (keys.hasNext()) {
                    String treePath = keys.next();
                    JobFile file = JobFile.parse(OfflineJson.object(fileJson, treePath));
                    if (file != null && OfflinePaths.isTreePath(treePath)) record.files.put(treePath, file);
                }
            }
        }
        return record;
    }

    /** What the downloader needs for one file. */
    static final class JobFile {
        String source;
        String parsedSource;
        boolean parsedDone;
        Long expectedSize;
        /** The server's strong ETag for the bytes in the part file; a part without one is not resumed. */
        String version;
        String error;
        long partBytes;

        JSONObject toJson() {
            JSONObject json = new JSONObject();
            OfflineJson.put(json, "source", source);
            OfflineJson.put(json, "parsedLyrics", parsedSource);
            OfflineJson.put(json, "parsedDone", parsedDone);
            OfflineJson.put(json, "expectedSize", expectedSize);
            OfflineJson.put(json, "version", version);
            OfflineJson.put(json, "error", error);
            OfflineJson.put(json, "partBytes", partBytes);
            return json;
        }

        static JobFile parse(JSONObject json) {
            if (json == null) return null;
            JobFile file = new JobFile();
            String source = OfflineJson.string(json, "source");
            file.source = OfflinePaths.isDownloadSource(source) ? source : null;
            String parsed = OfflineJson.string(json, "parsedLyrics");
            file.parsedSource = OfflinePaths.isLyricsSource(parsed) ? parsed : null;
            file.parsedDone = OfflineJson.bool(json, "parsedDone", false);
            Long expected = OfflineJson.integer(json, "expectedSize");
            file.expectedSize = expected != null && expected >= 0 ? expected : null;
            file.version = OfflinePaths.strongETag(OfflineJson.string(json, "version"));
            file.error = OfflineJson.string(json, "error");
            Long part = OfflineJson.integer(json, "partBytes");
            file.partBytes = part == null || part < 0 ? 0 : part;
            return file;
        }
    }

    /** A signed-in account on one server: the download's owner. */
    static final class Owner {
        final String serverUrl;
        final long userId;

        Owner(String serverUrl, long userId) {
            this.serverUrl = normalizeServer(serverUrl);
            this.userId = userId;
        }

        JSONObject toJson() {
            JSONObject json = new JSONObject();
            OfflineJson.put(json, "serverUrl", serverUrl);
            OfflineJson.put(json, "userId", userId);
            return json;
        }

        static Owner parse(JSONObject json) {
            String serverUrl = OfflineJson.string(json, "serverUrl");
            Long userId = OfflineJson.integer(json, "userId");
            if (serverUrl == null || serverUrl.trim().isEmpty() || userId == null) return null;
            return new Owner(serverUrl, userId);
        }

        @Override
        public boolean equals(Object other) {
            if (!(other instanceof Owner)) return false;
            Owner owner = (Owner) other;
            return userId == owner.userId && serverUrl.equals(owner.serverUrl);
        }

        @Override
        public int hashCode() {
            return Objects.hash(serverUrl, userId);
        }
    }

    /** Server addresses compare without trailing slashes, as the frontend stores them. */
    static String normalizeServer(String value) {
        String result = value == null ? "" : value.trim();
        while (result.endsWith("/")) result = result.substring(0, result.length() - 1);
        return result;
    }
}
