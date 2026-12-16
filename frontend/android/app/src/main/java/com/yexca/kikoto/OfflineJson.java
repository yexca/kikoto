package com.yexca.kikoto;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/** Null-safe reads of JSON values from untrusted plugin calls and stored files. */
final class OfflineJson {
    private OfflineJson() {}

    static String string(JSONObject object, String key) {
        if (object == null || !object.has(key) || object.isNull(key)) return null;
        Object value = object.opt(key);
        return value instanceof String ? (String) value : null;
    }

    static String string(JSONObject object, String key, String fallback) {
        String value = string(object, key);
        return value == null ? fallback : value;
    }

    static Long integer(JSONObject object, String key) {
        if (object == null || !object.has(key) || object.isNull(key)) return null;
        Object value = object.opt(key);
        if (!(value instanceof Number)) return null;
        double number = ((Number) value).doubleValue();
        if (Double.isNaN(number) || Double.isInfinite(number) || number != Math.rint(number)) return null;
        if (Math.abs(number) > 9_007_199_254_740_991d) return null;
        return ((Number) value).longValue();
    }

    static Double number(JSONObject object, String key) {
        if (object == null || !object.has(key) || object.isNull(key)) return null;
        Object value = object.opt(key);
        if (!(value instanceof Number)) return null;
        double number = ((Number) value).doubleValue();
        return Double.isNaN(number) || Double.isInfinite(number) ? null : number;
    }

    static boolean bool(JSONObject object, String key, boolean fallback) {
        if (object == null || !object.has(key) || object.isNull(key)) return fallback;
        Object value = object.opt(key);
        return value instanceof Boolean ? (Boolean) value : fallback;
    }

    static JSONObject object(JSONObject object, String key) {
        if (object == null || !object.has(key) || object.isNull(key)) return null;
        Object value = object.opt(key);
        return value instanceof JSONObject ? (JSONObject) value : null;
    }

    static JSONArray array(JSONObject object, String key) {
        if (object == null || !object.has(key) || object.isNull(key)) return null;
        Object value = object.opt(key);
        return value instanceof JSONArray ? (JSONArray) value : null;
    }

    /** A list of strings, or null when the value is missing or holds anything other than strings. */
    static List<String> strings(JSONObject object, String key) {
        JSONArray array = array(object, key);
        if (array == null) return null;
        List<String> result = new ArrayList<>(array.length());
        for (int index = 0; index < array.length(); index++) {
            Object value = array.opt(index);
            if (!(value instanceof String)) return null;
            result.add((String) value);
        }
        return result;
    }

    static JSONArray toArray(List<String> values) {
        JSONArray array = new JSONArray();
        for (String value : values == null ? Collections.<String>emptyList() : values) array.put(value);
        return array;
    }

    static JSONObject parseObject(String text) {
        if (text == null) return null;
        try {
            return new JSONObject(text);
        } catch (JSONException error) {
            return null;
        }
    }

    /** A JSON value copied through its text, so later changes to the source do not leak into it. */
    static Object copy(Object value) {
        if (value == null || value == JSONObject.NULL) return JSONObject.NULL;
        try {
            if (value instanceof JSONObject) return new JSONObject(value.toString());
            if (value instanceof JSONArray) return new JSONArray(value.toString());
        } catch (JSONException error) {
            return JSONObject.NULL;
        }
        return value;
    }

    static JSONObject copyObject(JSONObject value) {
        Object copied = copy(value);
        return copied instanceof JSONObject ? (JSONObject) copied : new JSONObject();
    }

    static void put(JSONObject object, String key, Object value) {
        try {
            object.put(key, value == null ? JSONObject.NULL : value);
        } catch (JSONException error) {
            throw new IllegalArgumentException(error);
        }
    }
}
