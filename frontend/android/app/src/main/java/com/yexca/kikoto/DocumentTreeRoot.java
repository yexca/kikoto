package com.yexca.kikoto;

import android.content.ContentResolver;
import android.database.Cursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.DocumentsContract;
import android.system.ErrnoException;
import android.system.Os;
import android.system.StructStatVfs;

import java.io.FileInputStream;
import java.io.FileNotFoundException;
import java.io.FileOutputStream;
import java.io.IOException;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * A folder the user picked through the Storage Access Framework. Only the
 * local external storage provider is used, so files open as seekable file
 * descriptors. Directory URIs are cached; file URIs come from the manifest,
 * so a file is never looked up by listing its folder.
 */
final class DocumentTreeRoot implements OfflineRoot {
    static final String EXTERNAL_STORAGE_AUTHORITY = "com.android.externalstorage.documents";
    private static final String FOLDER = "Kikoto";
    private static final String FILE_MIME = "application/octet-stream";
    /** How deep and wide the free-space probe looks for a file when the provider will not open a folder. */
    private static final int PROBE_DEPTH = 3;
    private static final int PROBE_FOLDERS = 8;

    private final ContentResolver resolver;
    private final Uri tree;
    private final Map<String, Uri> folders = new HashMap<>();
    /** A document whose descriptor answered the volume statistics last time. */
    private volatile Uri statProbe;

    DocumentTreeRoot(ContentResolver resolver, Uri tree) {
        this.resolver = resolver;
        this.tree = tree;
    }

    static boolean isLocalStorage(Uri tree) {
        return tree != null && EXTERNAL_STORAGE_AUTHORITY.equals(tree.getAuthority());
    }

    @Override
    public synchronized boolean available() {
        try {
            Uri root = DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree));
            try (Cursor cursor = resolver.query(root, new String[] {DocumentsContract.Document.COLUMN_DOCUMENT_ID}, null, null, null)) {
                return cursor != null && cursor.moveToFirst();
            }
        } catch (RuntimeException error) {
            folders.clear();
            return false;
        }
    }

    /**
     * The free space of the volume holding the tree: what the provider's root
     * reports where the provider lists its roots to this app, otherwise the
     * volume statistics of a descriptor the tree grant lets this app open.
     */
    @Override
    public Long freeBytes() {
        Long reported = rootAvailableBytes();
        return reported != null ? reported : volumeAvailableBytes();
    }

    /** COLUMN_AVAILABLE_BYTES of the provider root whose document holds the tree, or null when the provider does not say. */
    private Long rootAvailableBytes() {
        try {
            String treeId = DocumentsContract.getTreeDocumentId(tree);
            Uri roots = DocumentsContract.buildRootsUri(tree.getAuthority());
            try (Cursor cursor = resolver.query(roots, new String[] {
                DocumentsContract.Root.COLUMN_DOCUMENT_ID,
                DocumentsContract.Root.COLUMN_AVAILABLE_BYTES,
            }, null, null, null)) {
                if (cursor == null) return null;
                Long result = null;
                int matched = -1;
                while (cursor.moveToNext()) {
                    String rootDocument = cursor.getString(0);
                    if (rootDocument == null || cursor.isNull(1) || !holds(rootDocument, treeId)) continue;
                    if (rootDocument.length() <= matched) continue;
                    long value = cursor.getLong(1);
                    if (value < 0) continue;
                    matched = rootDocument.length();
                    result = value;
                }
                return result;
            }
        } catch (RuntimeException error) {
            // Providers usually keep their roots to the system's document UI.
            return null;
        }
    }

    /** Whether the root document {@code rootId} is the document {@code documentId} or one of its ancestors. */
    static boolean holds(String rootId, String documentId) {
        if (!documentId.startsWith(rootId)) return false;
        if (documentId.length() == rootId.length() || rootId.endsWith(":") || rootId.endsWith("/")) return true;
        char next = documentId.charAt(rootId.length());
        return next == '/' || next == ':';
    }

    /**
     * The available bytes of the file system behind the chosen folder, read
     * from a descriptor on the folder itself or, where the provider opens only
     * files, on a file near the top of the tree; null when neither opens.
     */
    private Long volumeAvailableBytes() {
        Uri known = statProbe;
        if (known != null) {
            Long free = statAvailableBytes(known);
            if (free != null) return free;
            statProbe = null;
        }
        try {
            Uri treeDocument = DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree));
            Long free = rememberProbe(treeDocument);
            if (free != null) return free;
            List<Uri> level = new ArrayList<>();
            level.add(treeDocument);
            for (int depth = 0; depth < PROBE_DEPTH && !level.isEmpty(); depth++) {
                List<Uri> next = new ArrayList<>();
                for (Uri folder : level) {
                    for (Child child : children(folder, true)) {
                        if (child.directory) {
                            if (next.size() < PROBE_FOLDERS) next.add(child.uri);
                            continue;
                        }
                        free = rememberProbe(child.uri);
                        if (free != null) return free;
                    }
                }
                level = next;
            }
        } catch (IOException | RuntimeException error) {
            return null;
        }
        return null;
    }

    private Long rememberProbe(Uri document) {
        Long free = statAvailableBytes(document);
        if (free != null) statProbe = document;
        return free;
    }

    private Long statAvailableBytes(Uri document) {
        try (ParcelFileDescriptor descriptor = resolver.openFileDescriptor(document, "r")) {
            if (descriptor == null) return null;
            StructStatVfs stat = Os.fstatvfs(descriptor.getFileDescriptor());
            long free = stat.f_bavail * stat.f_frsize;
            return free >= 0 ? free : null;
        } catch (IOException | ErrnoException | RuntimeException error) {
            return null;
        }
    }

    @Override
    public boolean replacesOnRename() {
        return false;
    }

    @Override
    public synchronized List<String> listFolders() throws IOException {
        List<String> result = new ArrayList<>();
        for (Child child : children(folder(""), false)) {
            if (child.directory) result.add(child.name);
        }
        return result;
    }

    @Override
    public Entry entry(String path, String uri) {
        return new Entry(path, uri);
    }

    @Override
    public synchronized List<String> list(String path) throws IOException {
        Uri parent = path.isEmpty() ? folder("") : existingFolder(path);
        if (parent == null) return null;
        List<String> result = new ArrayList<>();
        for (Child child : children(parent, true)) result.add(child.name);
        return result;
    }

    @Override
    public synchronized Entry find(String parentPath, String name) throws IOException {
        Uri parent = parentPath.isEmpty() ? folder("") : existingFolder(parentPath);
        if (parent == null) return null;
        Child child = child(parent, name);
        return child == null ? null : new Entry(join(parentPath, child.name), child.uri.toString());
    }

    @Override
    public synchronized Entry createFile(String parentPath, String name) throws IOException {
        Uri parent = folder(parentPath);
        Child existing = child(parent, name);
        if (existing != null) return new Entry(join(parentPath, existing.name), existing.uri.toString());
        Uri created;
        try {
            created = DocumentsContract.createDocument(resolver, parent, FILE_MIME, name);
        } catch (FileNotFoundException | RuntimeException error) {
            throw new IOException("Could not create an offline file.", error);
        }
        if (created == null) throw new IOException("Could not create an offline file.");
        // The provider renames a clashing name, so read back what it chose.
        return new Entry(join(parentPath, displayName(created, name)), created.toString());
    }

    @Override
    public synchronized Entry rename(Entry entry, String newName) throws IOException {
        Uri source = uri(entry);
        Uri renamed;
        try {
            renamed = DocumentsContract.renameDocument(resolver, source, newName);
        } catch (FileNotFoundException | RuntimeException error) {
            throw new IOException("Could not rename an offline file.", error);
        }
        // The provider may return a new URI; the manifest must keep that one.
        Uri result = renamed == null ? source : renamed;
        return new Entry(join(entry.parent(), displayName(result, newName)), result.toString());
    }

    @Override
    public synchronized void delete(Entry entry) throws IOException {
        Uri target;
        try {
            target = uri(entry);
        } catch (IOException missing) {
            return;
        }
        try {
            DocumentsContract.deleteDocument(resolver, target);
        } catch (FileNotFoundException ignored) {
            // Already gone.
        } catch (RuntimeException error) {
            throw new IOException("Could not delete an offline file.", error);
        }
        String prefix = entry.path + "/";
        folders.keySet().removeIf(path -> path.equals(entry.path) || path.startsWith(prefix));
    }

    @Override
    public synchronized long length(Entry entry) throws IOException {
        Uri target;
        try {
            target = uri(entry);
        } catch (IOException missing) {
            return -1;
        }
        try (Cursor cursor = resolver.query(target, new String[] {DocumentsContract.Document.COLUMN_SIZE}, null, null, null)) {
            if (cursor == null || !cursor.moveToFirst() || cursor.isNull(0)) return -1;
            return cursor.getLong(0);
        } catch (RuntimeException error) {
            return -1;
        }
    }

    @Override
    public Handle openRead(Entry entry) throws IOException {
        ParcelFileDescriptor descriptor = open(entry, "r");
        FileInputStream input = new FileInputStream(descriptor.getFileDescriptor());
        return new Handle(input.getChannel(), input, descriptor);
    }

    @Override
    public Handle openWrite(Entry entry, long offset) throws IOException {
        ParcelFileDescriptor descriptor = open(entry, "rw");
        FileOutputStream output = new FileOutputStream(descriptor.getFileDescriptor());
        try {
            output.getChannel().truncate(offset);
            output.getChannel().position(offset);
        } catch (IOException error) {
            output.close();
            descriptor.close();
            throw error;
        }
        return new Handle(output.getChannel(), output, descriptor);
    }

    private ParcelFileDescriptor open(Entry entry, String mode) throws IOException {
        Uri target;
        synchronized (this) {
            target = uri(entry);
        }
        try {
            ParcelFileDescriptor descriptor = resolver.openFileDescriptor(target, mode);
            if (descriptor == null) throw new IOException("Could not open an offline file.");
            return descriptor;
        } catch (RuntimeException error) {
            throw new IOException("Could not open an offline file.", error);
        }
    }

    /** The entry's document URI, from the manifest when it has one, otherwise found by path. */
    private Uri uri(Entry entry) throws IOException {
        if (entry.uri != null) return Uri.parse(entry.uri);
        Uri parent = entry.parent().isEmpty() ? folder("") : existingFolder(entry.parent());
        Child child = parent == null ? null : child(parent, entry.name());
        if (child == null) throw new FileNotFoundException("Offline file is missing.");
        return child.uri;
    }

    /** The folder at {@code path} below {@code Kikoto/}, created when missing. */
    private Uri folder(String path) throws IOException {
        Uri cached = folders.get(path);
        if (cached != null) return cached;
        Uri parent;
        String name;
        if (path.isEmpty()) {
            parent = DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree));
            name = FOLDER;
        } else {
            int slash = path.lastIndexOf('/');
            parent = folder(slash < 0 ? "" : path.substring(0, slash));
            name = path.substring(slash + 1);
        }
        Child child = child(parent, name);
        Uri result;
        if (child != null && child.directory) {
            result = child.uri;
        } else {
            try {
                result = DocumentsContract.createDocument(resolver, parent, DocumentsContract.Document.MIME_TYPE_DIR, name);
            } catch (FileNotFoundException | RuntimeException error) {
                throw new IOException("Could not create an offline folder.", error);
            }
            if (result == null) throw new IOException("Could not create an offline folder.");
            if (!name.equals(displayName(result, name))) {
                throw new IOException("The offline folder name is taken by a file.");
            }
        }
        folders.put(path, result);
        return result;
    }

    /** The folder at {@code path}, or null when it does not exist. */
    private Uri existingFolder(String path) throws IOException {
        Uri cached = folders.get(path);
        if (cached != null) return cached;
        int slash = path.lastIndexOf('/');
        Uri parent = slash < 0 ? folder("") : existingFolder(path.substring(0, slash));
        if (parent == null) return null;
        Child child = child(parent, path.substring(slash + 1));
        if (child == null || !child.directory) return null;
        folders.put(path, child.uri);
        return child.uri;
    }

    private Child child(Uri parent, String name) throws IOException {
        for (Child child : children(parent, true)) {
            if (child.name.equals(name)) return child;
        }
        return null;
    }

    private List<Child> children(Uri parent, boolean all) throws IOException {
        Uri query = DocumentsContract.buildChildDocumentsUriUsingTree(tree, DocumentsContract.getDocumentId(parent));
        List<Child> result = new ArrayList<>();
        try (Cursor cursor = resolver.query(query, new String[] {
            DocumentsContract.Document.COLUMN_DOCUMENT_ID,
            DocumentsContract.Document.COLUMN_DISPLAY_NAME,
            DocumentsContract.Document.COLUMN_MIME_TYPE,
        }, null, null, null)) {
            if (cursor == null) throw new IOException("Could not list an offline folder.");
            while (cursor.moveToNext()) {
                String id = cursor.getString(0);
                String name = cursor.getString(1);
                if (id == null || name == null) continue;
                boolean directory = DocumentsContract.Document.MIME_TYPE_DIR.equals(cursor.getString(2));
                if (!all && !directory) continue;
                result.add(new Child(name, DocumentsContract.buildDocumentUriUsingTree(tree, id), directory));
            }
        } catch (RuntimeException error) {
            throw new IOException("Could not list an offline folder.", error);
        }
        return result;
    }

    private String displayName(Uri document, String fallback) {
        try (Cursor cursor = resolver.query(document, new String[] {DocumentsContract.Document.COLUMN_DISPLAY_NAME}, null, null, null)) {
            if (cursor != null && cursor.moveToFirst() && !cursor.isNull(0)) return cursor.getString(0);
        } catch (RuntimeException ignored) {
            // The requested name is the best remaining guess.
        }
        return fallback;
    }

    private static String join(String parent, String name) {
        return parent == null || parent.isEmpty() ? name : parent + "/" + name;
    }

    private static final class Child {
        final String name;
        final Uri uri;
        final boolean directory;

        Child(String name, Uri uri, boolean directory) {
            this.name = name;
            this.uri = uri;
            this.directory = directory;
        }
    }
}
