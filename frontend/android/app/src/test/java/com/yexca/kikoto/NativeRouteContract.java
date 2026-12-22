package com.yexca.kikoto;

import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.List;

import org.json.JSONArray;
import org.json.JSONObject;

/** The routes of contract/native-routes.json, which the server, the web app, and both shells share. */
final class NativeRouteContract {
    /** The Gradle test task sets it to the repository's contract directory. */
    private static final String DIRECTORY_PROPERTY = "kikoto.contract";

    private NativeRouteContract() {}

    static List<String> paths(String group, String list) throws Exception {
        String directory = System.getProperty(DIRECTORY_PROPERTY);
        if (directory == null) throw new IllegalStateException(DIRECTORY_PROPERTY + " is not set");
        byte[] data = Files.readAllBytes(Paths.get(directory, "native-routes.json"));
        JSONArray values = new JSONObject(new String(data, StandardCharsets.UTF_8)).getJSONObject(group).getJSONArray(list);
        if (values.length() == 0) throw new IllegalStateException(group + "." + list + " is empty");
        List<String> paths = new ArrayList<>();
        for (int index = 0; index < values.length(); index++) paths.add(values.getString(index));
        return paths;
    }
}
