package com.yexca.kikoto;

import org.json.JSONObject;

import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.Map;

/**
 * The private {@code offline/moves.json}: every move of a downloaded work to
 * another location that has not finished. It survives the process, so a move
 * cut short by a crash is rolled back or finished at the next start.
 *
 * <p>The index's location for the work is the switch point. Until it names
 * the target, the source is the live copy and whatever is in the target is
 * the move's own partial copy; once it names the target, the source is a
 * leftover to delete.
 */
final class OfflineMoves {
    static final int VERSION = 1;
    /** Waiting for its turn; nothing is in the target yet. */
    static final String QUEUED = "queued";
    /** Copying into the target. */
    static final String COPYING = "copying";
    /** Cancelled while copying; the target copy still has to be deleted. */
    static final String CANCELLING = "cancelling";
    /** Stopped with an error; the work stays where it was. */
    static final String FAILED = "failed";
    /** The index names the target; the source still has to be deleted. */
    static final String SWITCHED = "switched";
    /** Given up; the target still holds the move's partial copy, which is deleted once it can be reached. */
    static final String DISCARD = "discard";

    final Map<String, Move> moves = new LinkedHashMap<>();

    static final class Move {
        /** Index location ids; the URIs tell a folder location apart if the index is ever rebuilt. */
        String from;
        String to;
        String fromUri;
        String toUri;
        String phase = QUEUED;
        String error;
        /** A failed move whose partial copy could not be deleted yet. */
        boolean partial;
        long copiedBytes;
        long totalBytes;
        long queuedAt;

        Move(String from, String fromUri, String to, String toUri) {
            this.from = from;
            this.fromUri = fromUri;
            this.to = to;
            this.toUri = toUri;
        }

        /** Whether the work's download has to wait: the move holds its files. */
        boolean holdsWork() {
            return QUEUED.equals(phase) || COPYING.equals(phase) || CANCELLING.equals(phase);
        }

        /** Whether the move is shown to the user: waiting, running, or failed. */
        boolean visible() {
            return holdsWork() || FAILED.equals(phase);
        }

        /** Whether the target holds this move's partial copy that nothing will finish. */
        boolean leavesPartial() {
            return DISCARD.equals(phase) || (FAILED.equals(phase) && partial);
        }

        JSONObject toJson() {
            JSONObject json = new JSONObject();
            OfflineJson.put(json, "from", from);
            OfflineJson.put(json, "to", to);
            OfflineJson.put(json, "fromUri", fromUri);
            OfflineJson.put(json, "toUri", toUri);
            OfflineJson.put(json, "phase", phase);
            OfflineJson.put(json, "error", error);
            OfflineJson.put(json, "partial", partial);
            OfflineJson.put(json, "copiedBytes", copiedBytes);
            OfflineJson.put(json, "totalBytes", totalBytes);
            OfflineJson.put(json, "queuedAt", queuedAt);
            return json;
        }

        static Move parse(JSONObject json) {
            String from = OfflineJson.string(json, "from");
            String to = OfflineJson.string(json, "to");
            String phase = OfflineJson.string(json, "phase");
            if (from == null || to == null || from.equals(to) || !isPhase(phase)) return null;
            Move move = new Move(from, OfflineJson.string(json, "fromUri"), to, OfflineJson.string(json, "toUri"));
            move.phase = phase;
            move.error = OfflineJson.string(json, "error");
            move.partial = OfflineJson.bool(json, "partial", false);
            Long copied = OfflineJson.integer(json, "copiedBytes");
            move.copiedBytes = copied == null || copied < 0 ? 0 : copied;
            Long total = OfflineJson.integer(json, "totalBytes");
            move.totalBytes = total == null || total < 0 ? 0 : total;
            Long queuedAt = OfflineJson.integer(json, "queuedAt");
            move.queuedAt = queuedAt == null ? 0 : queuedAt;
            return move;
        }
    }

    static boolean isPhase(String phase) {
        return QUEUED.equals(phase) || COPYING.equals(phase) || CANCELLING.equals(phase) ||
            FAILED.equals(phase) || SWITCHED.equals(phase) || DISCARD.equals(phase);
    }

    JSONObject toJson() {
        JSONObject json = new JSONObject();
        OfflineJson.put(json, "version", VERSION);
        JSONObject entries = new JSONObject();
        for (Map.Entry<String, Move> entry : moves.entrySet()) OfflineJson.put(entries, entry.getKey(), entry.getValue().toJson());
        OfflineJson.put(json, "moves", entries);
        return json;
    }

    static OfflineMoves parse(String text) {
        JSONObject json = OfflineJson.parseObject(text);
        if (json == null) return null;
        Long version = OfflineJson.integer(json, "version");
        JSONObject entries = OfflineJson.object(json, "moves");
        if (version == null || version != VERSION || entries == null) return null;
        OfflineMoves result = new OfflineMoves();
        Iterator<String> keys = entries.keys();
        while (keys.hasNext()) {
            String code = keys.next();
            Move move = Move.parse(OfflineJson.object(entries, code));
            if (move != null && OfflinePaths.isWorkCode(code)) result.moves.put(code, move);
        }
        return result;
    }
}
