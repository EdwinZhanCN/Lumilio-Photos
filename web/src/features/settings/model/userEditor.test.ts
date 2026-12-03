import { describe, expect, it } from "vite-plus/test";
import { createUserEditorState } from "./userEditor";

describe("createUserEditorState", () => {
  it("normalizes optional values and unknown roles for the local editor", () => {
    expect(
      createUserEditorState({
        username: "alex",
        display_name: "",
        role: "owner",
        is_active: false,
      }),
    ).toEqual({
      username: "alex",
      displayName: "",
      avatarAssetId: "",
      role: "user",
      isActive: false,
    });
  });
});
