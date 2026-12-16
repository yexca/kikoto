package com.yexca.kikoto;

import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.UriPermission;
import android.database.Cursor;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.Uri;
import android.os.Environment;
import android.provider.DocumentsContract;

import org.json.JSONObject;

import java.io.File;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.Executor;
import java.util.concurrent.Executors;

/**
 * The process-wide offline store: the {@link OfflineLibrary} with Android
 * storage, the stored session, the network state, and the download scheduler.
 * The plugin, the WebView client, the media notification, and the download
 * worker share it.
 */
final class KikotoOfflineStore implements OfflineLibrary.Host {
    /** Capacitor Preferences' default group and the keys the frontend writes. */
    static final String CAPACITOR_PREFERENCES = "CapacitorStorage";
    static final String SERVER_PREFERENCE_KEY = "kikoto:mobile-server-url";
    static final String SESSION_PREFERENCE_KEY = "kikoto:mobile-session-token";
    private static final String FOLDER = "Kikoto";
    private static final int TREE_GRANT = Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_GRANT_WRITE_URI_PERMISSION;

    interface Listener {
        void onEvent(String event, JSONObject data);
    }

    private static KikotoOfflineStore instance;

    final OfflineLibrary library;
    private final Context context;
    // WorkManager queries can block. Preserve submission order (including Wi-Fi
    // constraint changes) without holding the library lock while waiting.
    private final Executor scheduler = Executors.newSingleThreadExecutor();
    private final FileRoot privateRoot;
    private final Map<String, DocumentTreeRoot> trees = new HashMap<>();
    private FileRoot sdcardRoot;
    private File sdcardBase;
    private volatile Listener listener;
    private volatile Runnable notificationRequester;

    private KikotoOfflineStore(Context context) {
        this.context = context.getApplicationContext();
        this.privateRoot = new FileRoot(new File(this.context.getFilesDir(), FOLDER), () -> true);
        this.library = new OfflineLibrary(new File(this.context.getFilesDir(), "offline"), this);
    }

    static synchronized KikotoOfflineStore get(Context context) {
        if (instance == null) instance = new KikotoOfflineStore(context);
        return instance;
    }

    void setListener(Listener next) {
        listener = next;
    }

    void setNotificationRequester(Runnable next) {
        notificationRequester = next;
    }

    @Override
    public OfflineRoot privateRoot() {
        return privateRoot;
    }

    @Override
    public synchronized OfflineRoot sdcardRoot() {
        File[] directories = context.getExternalFilesDirs(null);
        File base = directories.length > 1 ? directories[1] : null;
        if (base == null || !Environment.MEDIA_MOUNTED.equals(Environment.getExternalStorageState(base))) return null;
        if (sdcardRoot == null || !base.equals(sdcardBase)) {
            sdcardBase = base;
            sdcardRoot = new FileRoot(new File(base, FOLDER), () -> Environment.MEDIA_MOUNTED.equals(Environment.getExternalStorageState(base)));
        }
        return sdcardRoot;
    }

    @Override
    public synchronized OfflineRoot treeRoot(String uri) {
        DocumentTreeRoot root = trees.get(uri);
        if (root == null) {
            root = new DocumentTreeRoot(context.getContentResolver(), Uri.parse(uri));
            trees.put(uri, root);
        }
        return root;
    }

    @Override
    public boolean treePermitted(String uri) {
        for (UriPermission permission : context.getContentResolver().getPersistedUriPermissions()) {
            if (permission.getUri().toString().equals(uri) && permission.isReadPermission() && permission.isWritePermission()) return true;
        }
        return false;
    }

    @Override
    public List<String[]> grantedTrees() {
        List<String[]> result = new ArrayList<>();
        for (UriPermission permission : context.getContentResolver().getPersistedUriPermissions()) {
            Uri uri = permission.getUri();
            if (!permission.isReadPermission() || !permission.isWritePermission() || !DocumentTreeRoot.isLocalStorage(uri)) continue;
            if (!DocumentsContract.isTreeUri(uri)) continue;
            result.add(new String[] {uri.toString(), treeLabel(context.getContentResolver(), uri)});
        }
        return result;
    }

    @Override
    public void releaseTree(String uri) {
        try {
            context.getContentResolver().releasePersistableUriPermission(Uri.parse(uri), TREE_GRANT);
        } catch (SecurityException ignored) {
            // The grant is already gone.
        }
        synchronized (this) {
            trees.remove(uri);
        }
    }

    @Override
    public String[] credentials() {
        SharedPreferences preferences = context.getSharedPreferences(CAPACITOR_PREFERENCES, Context.MODE_PRIVATE);
        String serverUrl = preferences.getString(SERVER_PREFERENCE_KEY, null);
        String token = preferences.getString(SESSION_PREFERENCE_KEY, null);
        if (serverUrl == null || serverUrl.trim().isEmpty() || token == null || token.trim().isEmpty()) return null;
        return new String[] {serverUrl.trim(), token.trim()};
    }

    @Override
    public boolean networkReady(boolean wifiOnly) {
        ConnectivityManager connectivity = context.getSystemService(ConnectivityManager.class);
        if (connectivity == null) return false;
        Network network = connectivity.getActiveNetwork();
        NetworkCapabilities capabilities = network == null ? null : connectivity.getNetworkCapabilities(network);
        if (capabilities == null || !capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) return false;
        return !wifiOnly || capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED);
    }

    @Override
    public void schedule(boolean wifiOnly, boolean replace) {
        scheduler.execute(() -> KikotoOfflineDownloadWorker.schedule(context, wifiOnly, replace));
    }

    @Override
    public void scheduleMove() {
        scheduler.execute(() -> KikotoOfflineMoveWorker.schedule(context));
    }

    @Override
    public void requestNotificationPermission() {
        Runnable requester = notificationRequester;
        if (requester != null) requester.run();
    }

    @Override
    public void emit(String event, JSONObject data) {
        Listener current = listener;
        if (current != null) current.onEvent(event, data);
    }

    static String treeLabel(ContentResolver resolver, Uri tree) {
        try {
            Uri document = DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree));
            try (Cursor cursor = resolver.query(document, new String[] {DocumentsContract.Document.COLUMN_DISPLAY_NAME}, null, null, null)) {
                if (cursor != null && cursor.moveToFirst() && !cursor.isNull(0)) return cursor.getString(0);
            }
        } catch (RuntimeException ignored) {
            // A folder without a readable name still works.
        }
        return "";
    }
}
