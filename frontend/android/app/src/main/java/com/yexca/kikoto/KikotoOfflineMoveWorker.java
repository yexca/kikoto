package com.yexca.kikoto;

import android.app.Notification;
import android.content.Context;
import android.content.pm.ServiceInfo;
import android.os.Build;

import androidx.annotation.NonNull;
import androidx.core.app.NotificationCompat;
import androidx.work.BackoffPolicy;
import androidx.work.ExistingWorkPolicy;
import androidx.work.ForegroundInfo;
import androidx.work.OneTimeWorkRequest;
import androidx.work.WorkInfo;
import androidx.work.WorkManager;
import androidx.work.Worker;
import androidx.work.WorkerParameters;

import org.json.JSONObject;

import java.util.List;
import java.util.concurrent.TimeUnit;

/**
 * Moves downloaded works between locations in a {@code dataSync} foreground
 * service, like the downloader, so a move goes on after the app is closed.
 * It needs no network. When Android stops it, the partial copy is deleted and
 * WorkManager runs the move again from the start.
 */
public class KikotoOfflineMoveWorker extends Worker {
    static final String UNIQUE_NAME = "kikoto-offline-move";
    private static final int NOTIFICATION_ID = 0x4b4d;

    private boolean foregroundRefused;

    public KikotoOfflineMoveWorker(@NonNull Context context, @NonNull WorkerParameters parameters) {
        super(context, parameters);
    }

    /** Queues the mover; a pending or running one picks up new moves by itself. */
    static void schedule(Context context) {
        OneTimeWorkRequest request = new OneTimeWorkRequest.Builder(KikotoOfflineMoveWorker.class)
            .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
            .build();
        WorkManager manager = WorkManager.getInstance(context);
        ExistingWorkPolicy policy = ExistingWorkPolicy.APPEND_OR_REPLACE;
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
        manager.enqueueUniqueWork(UNIQUE_NAME, policy, request);
    }

    @NonNull
    @Override
    public Result doWork() {
        OfflineLibrary library = KikotoOfflineStore.get(getApplicationContext()).library;
        OfflineMover.Outcome outcome = new OfflineMover(library).run(this::isStopped, this::showProgress);
        return outcome == OfflineMover.Outcome.IDLE ? Result.success() : Result.retry();
    }

    @Override
    public void onStopped() {
        super.onStopped();
        KikotoOfflineStore.get(getApplicationContext()).library.stopActiveMove();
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
            // background; the move goes on as ordinary background work.
            foregroundRefused = true;
        }
    }

    private ForegroundInfo foregroundInfo(String code) {
        Context context = getApplicationContext();
        KikotoOfflineDownloadWorker.createChannel(context);
        JSONObject progress = code == null ? null : KikotoOfflineStore.get(context).library.moveSnapshot(code);
        String title = progress == null ? "" : OfflineJson.string(progress, "title", "");
        Long copied = progress == null ? null : OfflineJson.integer(progress, "copiedBytes");
        Long total = progress == null ? null : OfflineJson.integer(progress, "totalBytes");
        NotificationCompat.Builder builder = new NotificationCompat.Builder(context, KikotoOfflineDownloadWorker.CHANNEL_ID)
            .setSmallIcon(android.R.drawable.stat_notify_sync)
            .setContentTitle(title.isEmpty() ? "Kikoto" : title)
            .setOnlyAlertOnce(true)
            .setOngoing(true)
            .setSilent(true)
            .setCategory(NotificationCompat.CATEGORY_PROGRESS)
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setContentIntent(KikotoOfflineDownloadWorker.openApp(context));
        if (copied != null && total != null && total > 0) {
            int percent = (int) Math.min(100, Math.max(0, copied * 100 / total));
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
}
