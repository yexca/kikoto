package com.yexca.kikoto;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Build;
import android.provider.DocumentsContract;

import androidx.activity.result.ActivityResult;
import androidx.core.app.ActivityCompat;
import androidx.core.content.ContextCompat;

import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.ActivityCallback;
import com.getcapacitor.annotation.CapacitorPlugin;

import org.json.JSONException;
import org.json.JSONObject;

import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Offline downloads for the web app: storage locations, the download queue,
 * and the downloaded works. Rejections carry an {@code OfflineErrorCode}.
 */
@CapacitorPlugin(name = "KikotoOfflineStore")
public class KikotoOfflineStorePlugin extends Plugin {
    private static final int NOTIFICATION_PERMISSION_REQUEST = 0x4b50;
    private static final String[] OPTION_NAMES = {"hideFromMedia", "wifiOnly", "manualOffline", "readLocal"};

    private KikotoOfflineStore store;
    private final ExecutorService pickerWork = Executors.newSingleThreadExecutor();

    @Override
    public void load() {
        store = KikotoOfflineStore.get(getContext());
        store.setListener((event, data) -> {
            try {
                notifyListeners(event, JSObject.fromJSONObject(data));
            } catch (JSONException ignored) {
                // Events are built from valid JSON.
            }
        });
        store.setNotificationRequester(this::requestNotificationPermission);
        // Work queued before the app was closed carries on.
        pickerWork.execute(() -> {
            if (store.library.hasRunnableJob()) store.schedule(store.library.wifiOnly(), false);
            if (store.library.hasRunnableMove()) store.scheduleMove();
        });
    }

    @Override
    protected void handleOnDestroy() {
        store.setListener(null);
        store.setNotificationRequester(null);
        pickerWork.shutdown();
        super.handleOnDestroy();
    }

    @PluginMethod
    public void locations(PluginCall call) {
        resolve(call, store.library.locations());
    }

    @PluginMethod
    public void pickTree(PluginCall call) {
        Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE).addFlags(
            Intent.FLAG_GRANT_READ_URI_PERMISSION |
                Intent.FLAG_GRANT_WRITE_URI_PERMISSION |
                Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION |
                Intent.FLAG_GRANT_PREFIX_URI_PERMISSION
        );
        startActivityForResult(call, intent, "treePicked");
    }

    @ActivityCallback
    private void treePicked(PluginCall call, ActivityResult result) {
        if (call == null) return;
        Intent data = result.getData();
        Uri tree = data == null ? null : data.getData();
        if (result.getResultCode() != Activity.RESULT_OK || tree == null) {
            call.resolve();
            return;
        }
        if (!DocumentTreeRoot.isLocalStorage(tree) || !DocumentsContract.isTreeUri(tree)) {
            call.reject("Only folders on this device's storage can hold downloads.", OfflineException.INVALID_REQUEST);
            return;
        }
        try {
            getContext().getContentResolver().takePersistableUriPermission(
                tree,
                Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_GRANT_WRITE_URI_PERMISSION
            );
        } catch (SecurityException error) {
            call.reject("The folder cannot be kept.", OfflineException.LOCATION_UNAVAILABLE);
            return;
        }
        pickerWork.execute(() -> {
            String label = KikotoOfflineStore.treeLabel(getContext().getContentResolver(), tree);
            resolve(call, store.library.addTree(tree.toString(), label));
        });
    }

    @PluginMethod
    public void setLocation(PluginCall call) {
        JSONObject location = call.getObject("location", call.getData());
        try {
            store.library.setLocation(location);
            call.resolve();
        } catch (OfflineException error) {
            reject(call, error);
        }
    }

    @PluginMethod
    public void options(PluginCall call) {
        resolve(call, store.library.options());
    }

    /** Changes the options the call names; an option left out keeps its value. */
    @PluginMethod
    public void setOptions(PluginCall call) {
        JSONObject options = call.getObject("options", call.getData());
        Boolean[] values = new Boolean[OPTION_NAMES.length];
        for (int index = 0; index < OPTION_NAMES.length; index++) {
            if (!options.has(OPTION_NAMES[index])) continue;
            Object value = options.opt(OPTION_NAMES[index]);
            if (!(value instanceof Boolean)) {
                call.reject("Options are true or false.", OfflineException.INVALID_REQUEST);
                return;
            }
            values[index] = (Boolean) value;
        }
        store.library.setOptions(values[0], values[1], values[2], values[3]);
        call.resolve();
    }

    @PluginMethod
    public void setOwner(PluginCall call) {
        JSONObject data = call.getData();
        JSONObject owner = data.has("owner") ? OfflineJson.object(data, "owner") : (data.has("serverUrl") ? data : null);
        if (data.has("owner") && !data.isNull("owner") && owner == null) {
            call.reject("Invalid owner.", OfflineException.INVALID_REQUEST);
            return;
        }
        OfflineRecord.Owner next = owner == null ? null : OfflineRecord.Owner.parse(owner);
        if (owner != null && next == null) {
            call.reject("Invalid owner.", OfflineException.INVALID_REQUEST);
            return;
        }
        store.library.setOwner(next);
        call.resolve();
    }

    @PluginMethod
    public void enqueue(PluginCall call) {
        JSONObject request = call.getObject("request", call.getData());
        try {
            store.library.enqueue(request);
            call.resolve();
        } catch (OfflineException error) {
            reject(call, error);
        }
    }

    @PluginMethod
    public void pause(PluginCall call) {
        try {
            store.library.pause(code(call));
            call.resolve();
        } catch (OfflineException error) {
            reject(call, error);
        }
    }

    @PluginMethod
    public void resume(PluginCall call) {
        try {
            store.library.resume(code(call));
            call.resolve();
        } catch (OfflineException error) {
            reject(call, error);
        }
    }

    @PluginMethod
    public void remove(PluginCall call) {
        try {
            store.library.remove(code(call));
            call.resolve();
        } catch (OfflineException error) {
            reject(call, error);
        }
    }

    @PluginMethod
    public void move(PluginCall call) {
        JSONObject location = OfflineJson.object(call.getData(), "location");
        try {
            String code = code(call);
            if (location == null) throw new OfflineException(OfflineException.INVALID_REQUEST, "A move needs its target location.");
            store.library.move(code, location);
            call.resolve();
        } catch (OfflineException error) {
            reject(call, error);
        }
    }

    @PluginMethod
    public void cancelMove(PluginCall call) {
        try {
            store.library.cancelMove(code(call));
            call.resolve();
        } catch (OfflineException error) {
            reject(call, error);
        }
    }

    @PluginMethod
    public void list(PluginCall call) {
        resolve(call, store.library.list());
    }

    @PluginMethod
    public void work(PluginCall call) {
        try {
            resolve(call, store.library.work(code(call)));
        } catch (OfflineException error) {
            reject(call, error);
        }
    }

    @PluginMethod
    public void remap(PluginCall call) {
        JSONObject data = call.getData();
        try {
            store.library.remap(code(call), OfflineJson.object(data, "mapping"), data.opt("detail"));
            call.resolve();
        } catch (OfflineException error) {
            reject(call, error);
        }
    }

    @PluginMethod
    public void setServerUnavailable(PluginCall call) {
        JSONObject data = call.getData();
        if (data.has("serverUrl") && !data.isNull("serverUrl") && OfflineJson.string(data, "serverUrl") == null) {
            call.reject("Invalid server address.", OfflineException.INVALID_REQUEST);
            return;
        }
        try {
            store.library.setServerUnavailable(code(call), OfflineJson.string(data, "serverUrl"));
            call.resolve();
        } catch (OfflineException error) {
            reject(call, error);
        }
    }

    @PluginMethod
    public void usage(PluginCall call) {
        resolve(call, store.library.usage());
    }

    private static String code(PluginCall call) throws OfflineException {
        String code = OfflineJson.string(call.getData(), "primaryCode");
        if (!OfflinePaths.isWorkCode(code)) throw new OfflineException(OfflineException.INVALID_REQUEST, "Invalid primary code.");
        return code;
    }

    /** Asks once, on the first download, to show its progress; downloads go on either way. */
    private void requestNotificationPermission() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return;
        if (ContextCompat.checkSelfPermission(getContext(), Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) return;
        Activity activity = getActivity();
        if (activity == null) return;
        activity.runOnUiThread(() -> ActivityCompat.requestPermissions(
            activity,
            new String[] {Manifest.permission.POST_NOTIFICATIONS},
            NOTIFICATION_PERMISSION_REQUEST
        ));
    }

    private static void resolve(PluginCall call, JSONObject data) {
        try {
            call.resolve(JSObject.fromJSONObject(data));
        } catch (JSONException error) {
            call.reject("Could not read offline downloads.", OfflineException.IO);
        }
    }

    private static void reject(PluginCall call, OfflineException error) {
        call.reject(error.getMessage(), error.code);
    }
}
