package com.yexca.kikoto;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

public class DocumentTreeRootTest {
    @Test
    public void freeSpaceComesFromTheRootThatHoldsTheChosenFolder() {
        assertTrue(DocumentTreeRoot.holds("primary:", "primary:Music/Kikoto"));
        assertTrue(DocumentTreeRoot.holds("primary:", "primary:"));
        assertTrue(DocumentTreeRoot.holds("0000-0000:Music", "0000-0000:Music/Kikoto"));

        assertFalse(DocumentTreeRoot.holds("primary:", "secondary:Kikoto"));
        assertFalse(DocumentTreeRoot.holds("0000-0000:Music", "0000-0000:Musical"));
        assertFalse(DocumentTreeRoot.holds("0000", "00001111:Kikoto"));
    }
}
