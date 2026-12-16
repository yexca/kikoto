package com.yexca.kikoto;

import java.io.File;
import java.io.IOException;
import java.io.RandomAccessFile;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.function.BooleanSupplier;

/** App private storage or the SD card's app-specific folder, through {@link java.io.File}. */
final class FileRoot implements OfflineRoot {
    private final File base;
    private final BooleanSupplier mounted;

    /**
     * @param base the {@code Kikoto} folder inside the location
     * @param mounted whether the volume holding it is present
     */
    FileRoot(File base, BooleanSupplier mounted) {
        this.base = base;
        this.mounted = mounted;
    }

    @Override
    public boolean available() {
        if (!mounted.getAsBoolean()) return false;
        File parent = base.getParentFile();
        return parent != null && (parent.isDirectory() || parent.mkdirs());
    }

    @Override
    public Long freeBytes() {
        File probe = base;
        while (probe != null && !probe.exists()) probe = probe.getParentFile();
        if (probe == null) return null;
        long usable = probe.getUsableSpace();
        return usable > 0 ? usable : null;
    }

    @Override
    public boolean replacesOnRename() {
        return true;
    }

    @Override
    public List<String> listFolders() throws IOException {
        if (!available()) throw new IOException("Offline location is unavailable.");
        File[] children = base.listFiles();
        if (children == null) return Collections.emptyList();
        List<String> result = new ArrayList<>();
        for (File child : children) {
            if (child.isDirectory()) result.add(child.getName());
        }
        return result;
    }

    @Override
    public Entry entry(String path, String uri) {
        return new Entry(path, null);
    }

    @Override
    public List<String> list(String path) throws IOException {
        File folder = file(path);
        if (!folder.isDirectory()) return null;
        String[] names = folder.list();
        if (names == null) throw new IOException("Could not list an offline folder.");
        List<String> result = new ArrayList<>();
        Collections.addAll(result, names);
        return result;
    }

    @Override
    public Entry find(String parentPath, String name) throws IOException {
        File file = file(join(parentPath, name));
        return file.exists() ? new Entry(join(parentPath, name), null) : null;
    }

    @Override
    public Entry createFile(String parentPath, String name) throws IOException {
        String path = join(parentPath, name);
        File file = file(path);
        File parent = file.getParentFile();
        if (parent != null && !parent.isDirectory() && !parent.mkdirs()) {
            throw new IOException("Could not create an offline folder.");
        }
        if (!file.exists() && !file.createNewFile() && !file.exists()) {
            throw new IOException("Could not create an offline file.");
        }
        return new Entry(path, null);
    }

    @Override
    public Entry rename(Entry entry, String newName) throws IOException {
        String path = join(entry.parent(), newName);
        if (!file(entry.path).renameTo(file(path))) throw new IOException("Could not rename an offline file.");
        return new Entry(path, null);
    }

    @Override
    public void delete(Entry entry) throws IOException {
        File target = file(entry.path);
        if (!deleteRecursively(target)) throw new IOException("Could not delete an offline file.");
    }

    @Override
    public long length(Entry entry) throws IOException {
        File file = file(entry.path);
        return file.isFile() ? file.length() : -1;
    }

    @Override
    public Handle openRead(Entry entry) throws IOException {
        RandomAccessFile file = new RandomAccessFile(file(entry.path), "r");
        return new Handle(file.getChannel(), file);
    }

    @Override
    public Handle openWrite(Entry entry, long offset) throws IOException {
        RandomAccessFile file = new RandomAccessFile(file(entry.path), "rw");
        try {
            file.getChannel().truncate(offset);
            file.getChannel().position(offset);
        } catch (IOException error) {
            file.close();
            throw error;
        }
        return new Handle(file.getChannel(), file);
    }

    private File file(String path) throws IOException {
        if (!OfflinePaths.isSafeRelativePath(path)) throw new IOException("Unsafe offline path.");
        return new File(base, path.replace('/', File.separatorChar));
    }

    private static String join(String parent, String name) {
        return parent == null || parent.isEmpty() ? name : parent + "/" + name;
    }

    private static boolean deleteRecursively(File file) {
        if (!file.exists()) return true;
        if (file.isDirectory()) {
            File[] children = file.listFiles();
            if (children != null) {
                for (File child : children) {
                    if (!deleteRecursively(child)) return false;
                }
            }
        }
        return file.delete() || !file.exists();
    }
}
