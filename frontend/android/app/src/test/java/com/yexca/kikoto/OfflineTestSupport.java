package com.yexca.kikoto;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.File;
import java.io.IOException;
import java.io.RandomAccessFile;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/** Fakes and builders shared by the offline download tests. */
final class OfflineTestSupport {
    static final String CODE = "RJ00000000";
    static final String SERVER = "http://127.0.0.1:7659";

    private OfflineTestSupport() {}

    /** A host with app storage in a temporary folder and an editable session. */
    static final class FakeHost implements OfflineLibrary.Host {
        final File base;
        final FileRoot privateRoot;
        final Map<String, FakeTreeRoot> trees = new HashMap<>();
        final List<String> granted = new ArrayList<>();
        final List<String> released = new ArrayList<>();
        final List<String> events = new ArrayList<>();
        final List<JSONObject> eventData = new ArrayList<>();
        String serverUrl = SERVER;
        String token = "synthetic-token";
        int schedules;
        int moveSchedules;
        int notificationRequests;

        FakeHost(File base) {
            this.base = base;
            this.privateRoot = new FileRoot(new File(base, "files/Kikoto"), () -> true);
        }

        File offlineDirectory() {
            return new File(base, "files/offline");
        }

        FakeTreeRoot addTree(String uri) {
            FakeTreeRoot root = new FakeTreeRoot(new File(base, "tree-" + trees.size()));
            trees.put(uri, root);
            granted.add(uri);
            return root;
        }

        @Override
        public OfflineRoot privateRoot() {
            return privateRoot;
        }

        @Override
        public OfflineRoot sdcardRoot() {
            return null;
        }

        @Override
        public OfflineRoot treeRoot(String uri) {
            return trees.get(uri);
        }

        @Override
        public boolean treePermitted(String uri) {
            return granted.contains(uri);
        }

        @Override
        public List<String[]> grantedTrees() {
            List<String[]> result = new ArrayList<>();
            for (String uri : granted) result.add(new String[] {uri, "Example Folder"});
            return result;
        }

        @Override
        public void releaseTree(String uri) {
            granted.remove(uri);
            released.add(uri);
        }

        @Override
        public String[] credentials() {
            if (serverUrl == null || token == null) return null;
            return new String[] {serverUrl, token};
        }

        @Override
        public boolean networkReady(boolean wifiOnly) {
            return true;
        }

        @Override
        public void schedule(boolean wifiOnly, boolean replace) {
            schedules++;
        }

        @Override
        public void scheduleMove() {
            moveSchedules++;
        }

        @Override
        public void requestNotificationPermission() {
            notificationRequests++;
        }

        @Override
        public void emit(String event, JSONObject data) {
            events.add(event);
            eventData.add(data);
        }
    }

    /**
     * Behaves like the external storage documents provider: every document
     * has a URI that a rename replaces, a clashing name gets a numbered
     * suffix instead of replacing a file, and the grant can go away.
     */
    static final class FakeTreeRoot implements OfflineRoot {
        final File base;
        final Map<String, String> pathsByUri = new HashMap<>();
        boolean available = true;
        boolean failDelete;
        Long free;
        private int generation;

        FakeTreeRoot(File base) {
            this.base = new File(base, "Kikoto");
        }

        @Override
        public boolean available() {
            return available;
        }

        @Override
        public Long freeBytes() {
            return free;
        }

        @Override
        public boolean replacesOnRename() {
            return false;
        }

        @Override
        public List<String> listFolders() throws IOException {
            requireAvailable();
            File[] children = base.listFiles();
            List<String> result = new ArrayList<>();
            if (children == null) return result;
            for (File child : children) {
                if (child.isDirectory()) result.add(child.getName());
            }
            Collections.sort(result);
            return result;
        }

        @Override
        public Entry entry(String path, String uri) {
            return new Entry(path, uri);
        }

        @Override
        public List<String> list(String path) throws IOException {
            requireAvailable();
            File folder = file(path);
            if (!folder.isDirectory()) return null;
            String[] names = folder.list();
            if (names == null) throw new IOException("list failed");
            List<String> result = new ArrayList<>();
            Collections.addAll(result, names);
            return result;
        }

        @Override
        public Entry find(String parentPath, String name) throws IOException {
            requireAvailable();
            String path = join(parentPath, name);
            return file(path).exists() ? new Entry(path, uriFor(path)) : null;
        }

        @Override
        public Entry createFile(String parentPath, String name) throws IOException {
            requireAvailable();
            String path = join(parentPath, name);
            File file = file(path);
            if (file.exists()) return new Entry(path, uriFor(path));
            file.getParentFile().mkdirs();
            if (!file.createNewFile()) throw new IOException("create failed");
            return new Entry(path, uriFor(path));
        }

        @Override
        public Entry rename(Entry entry, String newName) throws IOException {
            requireAvailable();
            String source = resolve(entry);
            String target = uniqueName(entry.parent(), newName);
            if (!file(source).renameTo(file(target))) throw new IOException("rename failed");
            pathsByUri.values().remove(source);
            return new Entry(target, uriFor(target));
        }

        @Override
        public void delete(Entry entry) throws IOException {
            requireAvailable();
            if (failDelete) throw new IOException("delete failed");
            String path = resolve(entry);
            deleteRecursively(file(path));
            pathsByUri.values().removeIf(value -> value.equals(path) || value.startsWith(path + "/"));
        }

        @Override
        public long length(Entry entry) throws IOException {
            requireAvailable();
            File file = file(resolve(entry));
            return file.isFile() ? file.length() : -1;
        }

        @Override
        public Handle openRead(Entry entry) throws IOException {
            requireAvailable();
            RandomAccessFile file = new RandomAccessFile(file(resolve(entry)), "r");
            return new Handle(file.getChannel(), file);
        }

        @Override
        public Handle openWrite(Entry entry, long offset) throws IOException {
            requireAvailable();
            RandomAccessFile file = new RandomAccessFile(file(resolve(entry)), "rw");
            file.getChannel().truncate(offset);
            file.getChannel().position(offset);
            return new Handle(file.getChannel(), file);
        }

        private String resolve(Entry entry) throws IOException {
            if (entry.uri == null) return entry.path;
            String path = pathsByUri.get(entry.uri);
            if (path == null) throw new IOException("stale document URI");
            return path;
        }

        private String uriFor(String path) {
            for (Map.Entry<String, String> known : pathsByUri.entrySet()) {
                if (known.getValue().equals(path)) return known.getKey();
            }
            String uri = "content://example.invalid/document/" + (++generation);
            pathsByUri.put(uri, path);
            return uri;
        }

        private String uniqueName(String parent, String name) {
            String path = join(parent, name);
            if (!file(path).exists()) return path;
            int dot = name.lastIndexOf('.');
            String stem = dot > 0 ? name.substring(0, dot) : name;
            String extension = dot > 0 ? name.substring(dot) : "";
            for (int counter = 1; ; counter++) {
                String candidate = join(parent, stem + " (" + counter + ")" + extension);
                if (!file(candidate).exists()) return candidate;
            }
        }

        private void requireAvailable() throws IOException {
            if (!available) throw new IOException("folder unavailable");
        }

        private File file(String path) {
            return new File(base, path);
        }

        private static String join(String parent, String name) {
            return parent == null || parent.isEmpty() ? name : parent + "/" + name;
        }
    }

    static void deleteRecursively(File file) {
        File[] children = file.listFiles();
        if (children != null) {
            for (File child : children) deleteRecursively(child);
        }
        file.delete();
    }

    static String read(File file) throws IOException {
        return new String(Files.readAllBytes(file.toPath()), StandardCharsets.UTF_8);
    }

    static void write(File file, String text) throws IOException {
        file.getParentFile().mkdirs();
        Files.write(file.toPath(), text.getBytes(StandardCharsets.UTF_8));
    }

    /** App storage as the chosen download location. */
    static JSONObject privateLocation() throws Exception {
        return new JSONObject().put("kind", "private");
    }

    static JSONObject treeLocation(String uri) throws Exception {
        return new JSONObject().put("kind", "tree").put("uri", uri).put("label", "Example");
    }

    static JSONObject workInfo() throws Exception {
        return new JSONObject()
            .put("title", "Example Work")
            .put("circle", "Example Circle")
            .put("voiceActors", new JSONArray().put("Example Voice"))
            .put("tags", new JSONArray().put("example"))
            .put("releaseDate", "2026-01-01")
            .put("ageRating", "general")
            .put("durationSeconds", 60)
            .put("description", "Example description");
    }

    static JSONObject file(String treePath, String kind, Long size, int locationId) throws Exception {
        return new JSONObject()
            .put("treePath", treePath)
            .put("kind", kind)
            .put("size", size == null ? JSONObject.NULL : size)
            .put("source", "/api/media/" + locationId + "/download");
    }

    static JSONObject mapping(String serverUrl, String... treePaths) throws Exception {
        JSONObject files = new JSONObject();
        int id = 1;
        for (String treePath : treePaths) {
            files.put(treePath, new JSONObject().put("mediaItemId", 100 + id).put("locationId", 200 + id));
            id++;
        }
        return new JSONObject()
            .put("serverUrl", serverUrl)
            .put("workId", 12)
            .put("mediaWorkId", 12)
            .put("files", files);
    }

    static JSONObject request(String serverUrl, JSONObject... files) throws Exception {
        JSONArray fileArray = new JSONArray();
        List<String> treePaths = new ArrayList<>();
        for (JSONObject file : files) {
            fileArray.put(file);
            treePaths.add(file.getString("treePath"));
        }
        return new JSONObject()
            .put("primaryCode", CODE)
            .put("work", workInfo())
            .put("detail", new JSONObject().put("id", 12).put("title", "Example Work"))
            .put("mapping", mapping(serverUrl, treePaths.toArray(new String[0])))
            .put("files", fileArray);
    }

    static JSONObject summary(OfflineLibrary library, String code) {
        JSONArray works = library.list().optJSONArray("works");
        for (int index = 0; index < works.length(); index++) {
            JSONObject work = works.optJSONObject(index);
            if (code.equals(work.optString("primaryCode"))) return work;
        }
        return null;
    }
}
