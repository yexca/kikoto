import { describe, expect, it } from "vitest";

import {
  emptyDLTreeSource,
  emptyOpenListSource,
  emptyRemoteSource,
  passwordFieldValue,
  sourcePayload,
  storedPasswordKept,
  storedSignInOf,
} from "./remoteSourceModel";

describe("sourcePayload", () => {
  it("keeps a stored OpenList password unless the draft replaces or clears it", () => {
    const stored = { ...emptyOpenListSource, credential: { username: "reader", hasPassword: true } };

    expect(sourcePayload(stored)).toHaveProperty("credential", { username: "reader" });
    expect(sourcePayload({ ...stored, credential: { ...stored.credential, password: "" } })).toHaveProperty(
      "credential",
      { username: "reader", password: "" },
    );
  });

  it("sends a DLTree token only when the draft sets one", () => {
    expect(sourcePayload(emptyDLTreeSource)).toHaveProperty("credential", { username: "" });
    const draft = {
      ...emptyDLTreeSource,
      credential: { username: "", hasPassword: false, password: "synthetic-token" },
    };
    expect(sourcePayload(draft)).toHaveProperty("credential", { username: "", password: "synthetic-token" });
  });

  it("sends no sign-in for a Kikoeru-compatible source", () => {
    expect(sourcePayload(emptyRemoteSource)).not.toHaveProperty("credential");
  });
});

describe("stored password", () => {
  const saved = {
    ...emptyOpenListSource,
    endpoint: {
      ...emptyOpenListSource.endpoint,
      baseUrl: "https://files.example.invalid",
      apiUrl: "https://files.example.invalid",
    },
    credential: { username: "reader", hasPassword: true },
  };

  it("is kept only while the username and address stay the same", () => {
    const stored = storedSignInOf(saved);

    expect(storedPasswordKept(saved, stored)).toBe(true);
    expect(storedPasswordKept({ ...saved, credential: { ...saved.credential, username: "another" } }, stored)).toBe(
      false,
    );
    expect(
      storedPasswordKept(
        { ...saved, endpoint: { ...saved.endpoint, apiUrl: "https://other.example.invalid" } },
        stored,
      ),
    ).toBe(false);
  });

  it("stays cleared when the field is emptied after a clear", () => {
    expect(passwordFieldValue("", { hasPassword: true })).toBeUndefined();
    expect(passwordFieldValue("", { hasPassword: false })).toBe("");
  });
});
