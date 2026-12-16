package com.yexca.kikoto;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;

import java.io.File;
import java.nio.file.Files;
import java.util.function.Function;

import org.junit.After;
import org.junit.Before;
import org.junit.Test;

public class OfflineMetadataFilesTest {
    private static final Function<String, String> JSON_ONLY = text -> text.startsWith("{") && text.endsWith("}") ? text : null;

    private File temp;

    @Before
    public void createTemp() throws Exception {
        temp = Files.createTempDirectory("kikoto-metadata").toFile();
    }

    @After
    public void deleteTemp() {
        OfflineTestSupport.deleteRecursively(temp);
    }

    @Test
    public void fileLocationReplacesTheManifestAndLeavesNoTemporaryCopy() throws Exception {
        FileRoot root = new FileRoot(new File(temp, "Kikoto"), () -> true);

        OfflineMetadataFiles.write(root, "RJ00000000", "manifest.json", "{\"n\":1}");
        OfflineMetadataFiles.write(root, "RJ00000000", "manifest.json", "{\"n\":2}");

        assertEquals("{\"n\":2}", OfflineMetadataFiles.read(root, "RJ00000000", "manifest.json", JSON_ONLY));
        assertNull(root.find("RJ00000000", "manifest.json.tmp"));
    }

    @Test
    public void documentTreeWritesNewDeletesOldAndRenamesWithoutANumberedCopy() throws Exception {
        OfflineTestSupport.FakeTreeRoot root = new OfflineTestSupport.FakeTreeRoot(temp);

        OfflineMetadataFiles.write(root, "RJ00000000", "manifest.json", "{\"n\":1}");
        OfflineRoot.Entry written = OfflineMetadataFiles.write(root, "RJ00000000", "manifest.json", "{\"n\":2}");

        assertEquals("RJ00000000/manifest.json", written.path);
        assertNull(root.find("RJ00000000", "manifest (1).json"));
        assertEquals("{\"n\":2}", OfflineMetadataFiles.read(root, "RJ00000000", "manifest.json", JSON_ONLY));
    }

    @Test
    public void aWriteInterruptedAfterDeletingTheOldManifestStillReadsTheNewOne() throws Exception {
        OfflineTestSupport.FakeTreeRoot root = new OfflineTestSupport.FakeTreeRoot(temp);
        // The app was killed between "delete old" and "rename": only the new copy exists.
        OfflineTestSupport.write(new File(root.base, "RJ00000000/manifest.json.tmp"), "{\"n\":3}");

        assertEquals("{\"n\":3}", OfflineMetadataFiles.read(root, "RJ00000000", "manifest.json", JSON_ONLY));
    }

    @Test
    public void aDamagedManifestFallsBackToTheCopyThatParses() throws Exception {
        FileRoot root = new FileRoot(new File(temp, "Kikoto"), () -> true);
        OfflineTestSupport.write(new File(temp, "Kikoto/RJ00000000/manifest.json"), "{\"n\":");
        OfflineTestSupport.write(new File(temp, "Kikoto/RJ00000000/manifest.json.tmp"), "{\"n\":4}");

        assertEquals("{\"n\":4}", OfflineMetadataFiles.read(root, "RJ00000000", "manifest.json", JSON_ONLY));
    }

    @Test
    public void privateFilesFallBackToTheirTemporaryCopy() throws Exception {
        File index = new File(temp, "offline/index.json");
        OfflineMetadataFiles.writePrivate(index, "{\"n\":5}");
        assertEquals("{\"n\":5}", OfflineMetadataFiles.readPrivate(index, JSON_ONLY));

        OfflineTestSupport.write(index, "broken");
        OfflineTestSupport.write(new File(temp, "offline/index.json.tmp"), "{\"n\":6}");
        assertNotNull(OfflineMetadataFiles.readPrivate(index, JSON_ONLY));
        assertEquals("{\"n\":6}", OfflineMetadataFiles.readPrivate(index, JSON_ONLY));
    }
}
