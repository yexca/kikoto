package com.yexca.kikoto;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/**
 * The public {@code manifest.json} in a work's folder: the work's details and
 * its file list. It never holds a user, a server address, server ids, or
 * server paths, because other apps can read a custom folder and it outlives
 * the app.
 */
final class OfflineManifest {
    static final int VERSION = 1;
    static final String STATE_PENDING = "pending";
    static final String STATE_COMPLETE = "complete";
    static final String STATE_FAILED = "failed";

    final String primaryCode;
    String downloadedAt;
    JSONObject work;
    String cover;
    String coverUri;
    final List<FileEntry> files = new ArrayList<>();

    OfflineManifest(String primaryCode, String downloadedAt, JSONObject work) {
        this.primaryCode = primaryCode;
        this.downloadedAt = downloadedAt;
        this.work = work == null ? new JSONObject() : work;
    }

    FileEntry file(String treePath) {
        for (FileEntry file : files) {
            if (file.treePath.equals(treePath)) return file;
        }
        return null;
    }

    List<String> storedPaths() {
        List<String> result = new ArrayList<>();
        for (FileEntry file : files) {
            result.add(file.storedPath);
            if (file.parsedLyrics != null) result.add(file.parsedLyrics);
        }
        if (cover != null) result.add(cover);
        return result;
    }

    static String parsedLyricsPath(int number) {
        return OfflinePaths.PRIVATE_DIR + "/lyrics/" + number + ".json";
    }

    /** The next free number for {@code .kikoto/lyrics/<n>.json}. */
    int nextParsedLyricsNumber() {
        int next = 1;
        for (FileEntry file : files) {
            if (file.parsedLyrics == null) continue;
            String name = file.parsedLyrics.substring(file.parsedLyrics.lastIndexOf('/') + 1);
            int dot = name.indexOf('.');
            try {
                next = Math.max(next, Integer.parseInt(dot < 0 ? name : name.substring(0, dot)) + 1);
            } catch (NumberFormatException ignored) {
                // A name the app did not write keeps its place; numbering continues past the others.
            }
        }
        return next;
    }

    int completeCount() {
        int count = 0;
        for (FileEntry file : files) {
            if (STATE_COMPLETE.equals(file.state)) count++;
        }
        return count;
    }

    boolean allComplete() {
        return !files.isEmpty() && completeCount() == files.size();
    }

    JSONObject toJson() {
        JSONObject json = new JSONObject();
        OfflineJson.put(json, "version", VERSION);
        OfflineJson.put(json, "primaryCode", primaryCode);
        OfflineJson.put(json, "downloadedAt", downloadedAt);
        OfflineJson.put(json, "work", work);
        OfflineJson.put(json, "cover", cover);
        OfflineJson.put(json, "coverUri", coverUri);
        JSONArray fileArray = new JSONArray();
        for (FileEntry file : files) fileArray.put(file.toJson());
        OfflineJson.put(json, "files", fileArray);
        return json;
    }

    /** Reads a manifest, or returns null when the text is not a manifest this app can use. */
    static OfflineManifest parse(String text) {
        JSONObject json = OfflineJson.parseObject(text);
        if (json == null) return null;
        Long version = OfflineJson.integer(json, "version");
        String code = OfflineJson.string(json, "primaryCode");
        JSONArray fileArray = OfflineJson.array(json, "files");
        if (version == null || version != VERSION || !OfflinePaths.isWorkCode(code) || fileArray == null) return null;
        OfflineManifest manifest = new OfflineManifest(
            code,
            OfflineJson.string(json, "downloadedAt", ""),
            OfflineJson.object(json, "work")
        );
        String cover = OfflineJson.string(json, "cover");
        manifest.cover = cover != null && OfflinePaths.isSafeRelativePath(cover) && cover.indexOf('/') < 0 ? cover : null;
        manifest.coverUri = manifest.cover == null ? null : OfflineJson.string(json, "coverUri");
        for (int index = 0; index < fileArray.length(); index++) {
            FileEntry file = FileEntry.parse(fileArray.optJSONObject(index));
            if (file != null && manifest.file(file.treePath) == null) manifest.files.add(file);
        }
        return manifest;
    }

    static final class FileEntry {
        final String treePath;
        String storedPath;
        String documentUri;
        Long size;
        final String kind;
        String state;
        List<String> lyrics;
        String parsedLyrics;
        String parsedLyricsUri;

        FileEntry(String treePath, String storedPath, String kind) {
            this.treePath = treePath;
            this.storedPath = storedPath;
            this.kind = kind;
            this.state = STATE_PENDING;
        }

        boolean complete() {
            return STATE_COMPLETE.equals(state);
        }

        JSONObject toJson() {
            JSONObject json = new JSONObject();
            OfflineJson.put(json, "treePath", treePath);
            OfflineJson.put(json, "storedPath", storedPath);
            OfflineJson.put(json, "documentUri", documentUri);
            OfflineJson.put(json, "size", size);
            OfflineJson.put(json, "kind", kind);
            OfflineJson.put(json, "state", state);
            if (lyrics != null) OfflineJson.put(json, "lyrics", OfflineJson.toArray(lyrics));
            if (parsedLyrics != null) {
                OfflineJson.put(json, "parsedLyrics", parsedLyrics);
                OfflineJson.put(json, "parsedLyricsUri", parsedLyricsUri);
            }
            return json;
        }

        static FileEntry parse(JSONObject json) {
            if (json == null) return null;
            String treePath = OfflineJson.string(json, "treePath");
            String storedPath = OfflineJson.string(json, "storedPath");
            String kind = OfflineJson.string(json, "kind");
            String state = OfflineJson.string(json, "state");
            if (
                !OfflinePaths.isTreePath(treePath) ||
                !OfflinePaths.isSafeRelativePath(storedPath) ||
                !isKind(kind) ||
                !(STATE_PENDING.equals(state) || STATE_COMPLETE.equals(state) || STATE_FAILED.equals(state))
            ) {
                return null;
            }
            FileEntry file = new FileEntry(treePath, storedPath, kind);
            file.documentUri = OfflineJson.string(json, "documentUri");
            Long size = OfflineJson.integer(json, "size");
            file.size = size != null && size >= 0 ? size : null;
            file.state = state;
            file.lyrics = OfflineJson.strings(json, "lyrics");
            String parsed = OfflineJson.string(json, "parsedLyrics");
            if (parsed != null && OfflinePaths.isSafeRelativePath(parsed)) {
                file.parsedLyrics = parsed;
                file.parsedLyricsUri = OfflineJson.string(json, "parsedLyricsUri");
            }
            return file;
        }
    }

    static boolean isKind(String kind) {
        return "audio".equals(kind) || "text".equals(kind);
    }
}
