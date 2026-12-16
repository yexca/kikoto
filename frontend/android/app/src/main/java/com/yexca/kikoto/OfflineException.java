package com.yexca.kikoto;

/** A refused offline store call; {@link #code} is one of the plugin contract's error codes. */
final class OfflineException extends Exception {
    static final String INSUFFICIENT_SPACE = "insufficient-space";
    static final String LOCATION_UNAVAILABLE = "location-unavailable";
    static final String NEEDS_LOGIN = "needs-login";
    static final String INVALID_REQUEST = "invalid-request";
    static final String HTTP = "http";
    static final String SIZE_MISMATCH = "size-mismatch";
    static final String IO = "io";
    /** No download location is chosen, or the chosen one cannot be used now. */
    static final String LOCATION_REQUIRED = "location-required";
    /** The work is downloading or moving, so this change has to wait. */
    static final String BUSY = "busy";
    /** The move target already holds a folder for this work that the app did not make. */
    static final String TARGET_EXISTS = "target-exists";

    final String code;

    OfflineException(String code, String message) {
        super(message);
        this.code = code;
    }
}
