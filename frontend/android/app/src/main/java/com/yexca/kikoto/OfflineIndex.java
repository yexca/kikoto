package com.yexca.kikoto;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

/**
 * The private {@code offline/index.json}: the known locations and a cached
 * summary of every downloaded work, so a cold start does not read every
 * manifest. It is rebuilt from the manifests when it is lost.
 */
final class OfflineIndex {
    static final int VERSION = 1;
    static final String PRIVATE = "private";
    static final String SDCARD = "sdcard";
    static final String TREE_PREFIX = "tree-";

    final List<Location> locations = new ArrayList<>();
    final Map<String, Work> works = new LinkedHashMap<>();
    /**
     * Works removed while their location was out of reach, as codes by
     * location id: their files are deleted once the location is back, and
     * until then a scan does not take them in again.
     */
    final Map<String, Set<String>> removals = new LinkedHashMap<>();

    void addRemoval(String locationId, String code) {
        removals.computeIfAbsent(locationId, ignored -> new LinkedHashSet<>()).add(code);
    }

    boolean removalPending(String locationId, String code) {
        Set<String> codes = removals.get(locationId);
        return codes != null && codes.contains(code);
    }

    Location location(String id) {
        for (Location location : locations) {
            if (location.id.equals(id)) return location;
        }
        return null;
    }

    Location treeByUri(String uri) {
        for (Location location : locations) {
            if (location.uri != null && location.uri.equals(uri)) return location;
        }
        return null;
    }

    String nextTreeId() {
        int next = 1;
        for (Location location : locations) {
            if (!location.id.startsWith(TREE_PREFIX)) continue;
            try {
                next = Math.max(next, Integer.parseInt(location.id.substring(TREE_PREFIX.length())) + 1);
            } catch (NumberFormatException ignored) {
                // Only ids this app wrote are numbered.
            }
        }
        return TREE_PREFIX + next;
    }

    boolean hasWorksIn(String locationId) {
        for (Work work : works.values()) {
            if (work.location.equals(locationId)) return true;
        }
        return false;
    }

    JSONObject toJson() {
        JSONObject json = new JSONObject();
        OfflineJson.put(json, "version", VERSION);
        JSONArray locationArray = new JSONArray();
        for (Location location : locations) locationArray.put(location.toJson());
        OfflineJson.put(json, "locations", locationArray);
        JSONObject workJson = new JSONObject();
        for (Map.Entry<String, Work> entry : works.entrySet()) OfflineJson.put(workJson, entry.getKey(), entry.getValue().toJson());
        OfflineJson.put(json, "works", workJson);
        if (!removals.isEmpty()) {
            JSONObject removalJson = new JSONObject();
            for (Map.Entry<String, Set<String>> entry : removals.entrySet()) {
                JSONArray codes = new JSONArray();
                for (String code : entry.getValue()) codes.put(code);
                OfflineJson.put(removalJson, entry.getKey(), codes);
            }
            OfflineJson.put(json, "removals", removalJson);
        }
        return json;
    }

    static OfflineIndex parse(String text) {
        JSONObject json = OfflineJson.parseObject(text);
        if (json == null) return null;
        Long version = OfflineJson.integer(json, "version");
        JSONArray locationArray = OfflineJson.array(json, "locations");
        JSONObject workJson = OfflineJson.object(json, "works");
        if (version == null || version != VERSION || locationArray == null || workJson == null) return null;
        OfflineIndex index = new OfflineIndex();
        for (int position = 0; position < locationArray.length(); position++) {
            Location location = Location.parse(locationArray.optJSONObject(position));
            if (location != null && index.location(location.id) == null) index.locations.add(location);
        }
        Iterator<String> keys = workJson.keys();
        while (keys.hasNext()) {
            String code = keys.next();
            Work work = Work.parse(OfflineJson.object(workJson, code));
            if (work != null && OfflinePaths.isWorkCode(code) && index.location(work.location) != null) index.works.put(code, work);
        }
        JSONObject removalJson = OfflineJson.object(json, "removals");
        if (removalJson != null) {
            Iterator<String> locationIds = removalJson.keys();
            while (locationIds.hasNext()) {
                String locationId = locationIds.next();
                JSONArray codes = OfflineJson.array(removalJson, locationId);
                if (codes == null || index.location(locationId) == null) continue;
                for (int position = 0; position < codes.length(); position++) {
                    String code = codes.optString(position, null);
                    if (OfflinePaths.isWorkCode(code)) index.addRemoval(locationId, code);
                }
            }
        }
        return index;
    }

    static final class Location {
        final String id;
        final String uri;
        String label;

        Location(String id, String uri, String label) {
            this.id = id;
            this.uri = uri;
            this.label = label;
        }

        boolean isTree() {
            return id.startsWith(TREE_PREFIX);
        }

        JSONObject toJson() {
            JSONObject json = new JSONObject();
            OfflineJson.put(json, "id", id);
            if (uri != null) OfflineJson.put(json, "uri", uri);
            if (label != null) OfflineJson.put(json, "label", label);
            return json;
        }

        /** The plugin contract's {@code OfflineLocation}. */
        JSONObject toContract() {
            JSONObject json = new JSONObject();
            if (isTree()) {
                OfflineJson.put(json, "kind", "tree");
                OfflineJson.put(json, "uri", uri);
                OfflineJson.put(json, "label", label == null ? "" : label);
            } else {
                OfflineJson.put(json, "kind", id);
            }
            return json;
        }

        static Location parse(JSONObject json) {
            String id = OfflineJson.string(json, "id");
            if (id == null) return null;
            if (PRIVATE.equals(id) || SDCARD.equals(id)) return new Location(id, null, null);
            String uri = OfflineJson.string(json, "uri");
            if (!id.startsWith(TREE_PREFIX) || uri == null || uri.isEmpty()) return null;
            return new Location(id, uri, OfflineJson.string(json, "label", ""));
        }
    }

    /** One work's cached summary; the manifest stays the source of truth for its files. */
    static final class Work {
        String location;
        long bytes;
        String state;
        String title = "";
        String circle = "";
        int fileCount;
        int completeFileCount;
        Long totalBytes;
        boolean hasCover;
        String downloadedAt = "";
        String serverUnavailable;

        Work(String location) {
            this.location = location;
        }

        JSONObject toJson() {
            JSONObject json = new JSONObject();
            OfflineJson.put(json, "location", location);
            OfflineJson.put(json, "bytes", bytes);
            OfflineJson.put(json, "state", state);
            OfflineJson.put(json, "title", title);
            OfflineJson.put(json, "circle", circle);
            OfflineJson.put(json, "fileCount", fileCount);
            OfflineJson.put(json, "completeFileCount", completeFileCount);
            OfflineJson.put(json, "totalBytes", totalBytes);
            OfflineJson.put(json, "hasCover", hasCover);
            OfflineJson.put(json, "downloadedAt", downloadedAt);
            OfflineJson.put(json, "serverUnavailable", serverUnavailable);
            return json;
        }

        static Work parse(JSONObject json) {
            String location = OfflineJson.string(json, "location");
            if (location == null) return null;
            Work work = new Work(location);
            Long bytes = OfflineJson.integer(json, "bytes");
            work.bytes = bytes == null ? 0 : bytes;
            work.state = OfflineJson.string(json, "state");
            work.title = OfflineJson.string(json, "title", "");
            work.circle = OfflineJson.string(json, "circle", "");
            Long fileCount = OfflineJson.integer(json, "fileCount");
            work.fileCount = fileCount == null ? 0 : fileCount.intValue();
            Long complete = OfflineJson.integer(json, "completeFileCount");
            work.completeFileCount = complete == null ? 0 : complete.intValue();
            work.totalBytes = OfflineJson.integer(json, "totalBytes");
            work.hasCover = OfflineJson.bool(json, "hasCover", false);
            work.downloadedAt = OfflineJson.string(json, "downloadedAt", "");
            work.serverUnavailable = OfflineJson.string(json, "serverUnavailable");
            return work;
        }
    }
}
