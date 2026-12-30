package com.yexca.kikoto;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.Build;

import androidx.annotation.NonNull;
import androidx.core.app.NotificationCompat;
import androidx.work.BackoffPolicy;
import androidx.work.Constraints;
import androidx.work.ExistingWorkPolicy;
import androidx.work.ForegroundInfo;
import androidx.work.NetworkType;
import androidx.work.OneTimeWorkRequest;
import androidx.work.WorkInfo;
import androidx.work.WorkManager;
import androidx.work.Worker;
import androidx.work.WorkerParameters;

import org.json.JSONObject;

import java.util.List;
import java.util.concurrent.TimeUnit;

/**
 * Runs offline downloads in a {@code dataSync} foreground service, so they go
 * on after the app is closed or killed. The work carries no input data: the
 * session comes from the stored preferences when it runs. When Android stops
 * it, including at the Android 15+ {@code dataSync} time limit, progress is
 * kept in the {@code .part} files and WorkManager runs it again later.
 */
public class KikotoOfflineDownloadWorker extends Worker {
    static final String UNIQUE_NAME = "kikoto-offline-download";
    static final String CHANNEL_ID = "kikoto_downloads";
    private static final int NOTIFICATION_ID = 0x4b4f;

    private boolean foregroundRefused;

    public KikotoOfflineDownloadWorker(@NonNull Context context, @NonNull WorkerParameters parameters) {
        super(context, parameters);
    }

    /**
     * Queues the downloader. A pending run picks up new works by itself; while
     * one runs, another is appended so nothing added at its end is missed.
     * {@code replace} restarts it with new network constraints.
     */
    static void schedule(Context context, boolean wifiOnly, boolean replace) {
        Constraints constraints = new Constraints.Builder()
            .setRequiredNetworkType(wifiOnly ? NetworkType.UNMETERED : NetworkType.CONNECTED)
            .build();
        OneTimeWorkRequest request = new OneTimeWorkRequest.Builder(KikotoOfflineDownloadWorker.class)
            .setConstraints(constraints)
            .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
            .build();
        WorkManager manager = WorkManager.getInstance(context);
        ExistingWorkPolicy policy = ExistingWorkPolicy.APPEND_OR_REPLACE;
        if (replace) {
            policy = ExistingWorkPolicy.REPLACE;
        } else {
            try {
                List<WorkInfo> infos = manager.getWorkInfosForUniqueWork(UNIQUE_NAME).get(5, TimeUnit.SECONDS);
                boolean running = false;
                boolean waiting = false;
                for (WorkInfo info : infos) {
                    if (info.getState() == WorkInfo.State.RUNNING) running = true;
                    if (info.getState() == WorkInfo.State.ENQUEUED || info.getState() == WorkInfo.State.BLOCKED) waiting = true;
                }
                if (waiting && !running) policy = ExistingWorkPolicy.KEEP;
            } catch (Exception ignored) {
                // Appending is always safe; at worst an extra run finds nothing to do.
            }
        }
        manager.enqueueUniqueWork(UNIQUE_NAME, policy, request);
    }

    @NonNull
    @Override
    public Result doWork() {
        OfflineLibrary library = KikotoOfflineStore.get(getApplicationContext()).library;
        OfflineDownloader.Outcome outcome = new OfflineDownloader(library).run(this::isStopped, this::showProgress);
        switch (outcome) {
            case IDLE:
                return Result.success();
            case RETRY:
                return Result.retry();
            default:
                // A stopped worker is run again by WorkManager; this result is not used.
                return Result.retry();
        }
    }

    @Override
    public void onStopped() {
        super.onStopped();
        KikotoOfflineStore.get(getApplicationContext()).library.abortActive();
    }

    @NonNull
    @Override
    public ForegroundInfo getForegroundInfo() {
        return foregroundInfo(null);
    }

    private void showProgress(String code) {
        if (foregroundRefused || isStopped()) return;
        try {
            setForegroundAsync(foregroundInfo(code)).get(10, TimeUnit.SECONDS);
        } catch (Exception error) {
            // Android refuses a new dataSync service after its daily limit or from the
            // background; the download goes on as ordinary background work.
            foregroundRefused = true;
        }
    }

    private ForegroundInfo foregroundInfo(String code) {
        Context context = getApplicationContext();
        createChannel(context);
        JSONObject progress = code == null ? null : KikotoOfflineStore.get(context).library.progressSnapshot(code);
        String title = progress == null ? "" : OfflineJson.string(progress, "title", "");
        Long downloaded = progress == null ? null : OfflineJson.integer(progress, "downloadedBytes");
        Long total = progress == null ? null : OfflineJson.integer(progress, "totalBytes");
        NotificationCompat.Builder builder = new NotificationCompat.Builder(context, CHANNEL_ID)
            .setSmallIcon(android.R.drawable.stat_sys_download)
            .setContentTitle(title.isEmpty() ? "Kikoto" : title)
            .setOnlyAlertOnce(true)
            .setOngoing(true)
            .setSilent(true)
            .setCategory(NotificationCompat.CATEGORY_PROGRESS)
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setContentIntent(openApp(context));
        if (downloaded != null && total != null && total > 0) {
            int percent = (int) Math.min(100, Math.max(0, downloaded * 100 / total));
            builder.setProgress(100, percent, false);
        } else {
            builder.setProgress(0, 0, true);
        }
        Notification notification = builder.build();
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            return new ForegroundInfo(NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        }
        return new ForegroundInfo(NOTIFICATION_ID, notification);
    }

    static PendingIntent openApp(Context context) {
        Intent intent = new Intent(context, MainActivity.class)
            .setAction(Intent.ACTION_MAIN)
            .addCategory(Intent.CATEGORY_LAUNCHER)
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP);
        return PendingIntent.getActivity(context, NOTIFICATION_ID, intent, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    static void createChannel(Context context) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return;
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        if (manager == null) return;
        // An existing channel takes the name again, so it follows a changed system language.
        String name = context.getString(R.string.downloads_channel);
        NotificationChannel existing = manager.getNotificationChannel(CHANNEL_ID);
        if (existing != null && name.contentEquals(existing.getName())) return;
        NotificationChannel channel = new NotificationChannel(CHANNEL_ID, name, NotificationManager.IMPORTANCE_LOW);
        channel.setDescription(context.getString(R.string.downloads_channel_description));
        manager.createNotificationChannel(channel);
    }
}
