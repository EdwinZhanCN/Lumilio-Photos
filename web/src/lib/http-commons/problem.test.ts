import { createInstance } from "i18next";
import { describe, expect, it } from "vite-plus/test";
import en from "@/locales/en/translation.json";
import zh from "@/locales/zh/translation.json";
import {
  localizeProblem,
  localizeProblemReference,
  normalizeProblem,
  normalizeProblemReference,
} from "./problem";

async function translator(language: "en" | "zh") {
  const instance = createInstance();
  await instance.init({
    lng: language,
    fallbackLng: "en",
    resources: { en: { translation: en }, zh: { translation: zh } },
  });

  return instance.t;
}

describe("Problem Details", () => {
  it("localizes a known type from the current language and ignores injected prose", async () => {
    const normalized = normalizeProblem({
      type: "https://lumilio.org/problems/auth/invalid-credentials",
      status: 401,
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      title: "INJECTED TITLE",
      detail: "INJECTED DETAIL",
      message: "INJECTED MESSAGE",
      error: "INJECTED ERROR",
    });

    expect(localizeProblem(normalized, await translator("en"), "Sign-in failed.")).toBe(
      "The username or password is incorrect.",
    );
    expect(localizeProblem(normalized, await translator("zh"), "登录失败。")).toBe(
      "用户名或密码不正确。",
    );
  });

  it("interpolates bounded typed extension fields", async () => {
    const value = normalizeProblem({
      type: "https://lumilio.org/problems/auth/rate-limited",
      status: 429,
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      retry_after_seconds: 12,
    });
    expect(localizeProblem(value, await translator("en"), "Try again.")).toBe(
      "Too many attempts. Try again in 12 seconds.",
    );
    expect(localizeProblem(value, await translator("zh"), "请重试。")).toBe(
      "尝试次数过多，请在 12 秒后重试。",
    );
  });

  it("localizes transport-neutral Problem References", async () => {
    const reference = normalizeProblemReference({
      type: "https://lumilio.org/problems/upload/processing-failed",
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      retryable: true,
    });
    expect(localizeProblemReference(reference, await translator("en"), "Upload failed.")).toBe(
      "The upload could not be processed.",
    );
    expect(localizeProblemReference(reference, await translator("zh"), "上传失败。")).toBe(
      "无法处理此上传。",
    );
  });

  it("uses the translator's current runtime language", async () => {
    const instance = createInstance();
    await instance.init({
      lng: "en",
      fallbackLng: "en",
      resources: { en: { translation: en }, zh: { translation: zh } },
    });
    const value = normalizeProblem({
      type: "https://lumilio.org/problems/auth/permission-denied",
      status: 403,
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
    });
    expect(localizeProblem(value, instance.t, "Denied.")).toBe(
      "You do not have permission to do that.",
    );
    await instance.changeLanguage("zh");
    expect(localizeProblem(value, instance.t, "已拒绝。")).toBe("你没有执行此操作的权限。");
  });

  it("keeps abort and network failures structured and on the operation fallback", async () => {
    const t = await translator("en");
    expect(normalizeProblem(new DOMException("cancelled", "AbortError"))).toEqual({
      kind: "abort",
    });
    expect(normalizeProblem(new TypeError("offline"))).toEqual({ kind: "network" });
    expect(localizeProblem(new DOMException("cancelled", "AbortError"), t, "Cancelled.")).toBe(
      "Cancelled.",
    );
    expect(localizeProblem(new TypeError("offline"), t, "Check your connection.")).toBe(
      "Check your connection.",
    );
  });

  it.each([
    undefined,
    null,
    {},
    { type: "about:blank", status: 500, instance: "urn:lumilio:problem:x" },
    {
      type: "https://lumilio.org/problems/future/new-problem",
      status: 500,
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
    },
  ])("uses the operation fallback for malformed, generic, and future Problems", async (value) => {
    const fallback = "The operation could not be completed.";
    expect(localizeProblem(normalizeProblem(value), await translator("en"), fallback)).toBe(
      fallback,
    );
  });
});

describe("storage consent Problems", () => {
  it("keeps the bounded risk codes and assessment token of a confirmation-required Problem", async () => {
    const value = normalizeProblem({
      type: "https://lumilio.org/problems/storage/confirmation-required",
      status: 409,
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      risks: ["removable_storage", "non_default_location"],
      assessment_token: "v1.0123",
      detail: "INJECTED",
    });
    expect(value).toMatchObject({
      kind: "problem",
      risks: ["removable_storage", "non_default_location"],
      assessmentToken: "v1.0123",
    });
    expect(localizeProblem(value, await translator("en"), "Create failed.")).toBe(
      "Review and acknowledge the storage risks before continuing.",
    );
    expect(localizeProblem(value, await translator("zh"), "创建失败。")).toBe(
      "请先查看并确认存储风险，然后再继续。",
    );
  });

  it("drops oversized or non-string risk lists instead of trusting them", () => {
    const tooMany = normalizeProblem({
      type: "https://lumilio.org/problems/storage/confirmation-required",
      status: 409,
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      risks: Array.from({ length: 17 }, (_, index) => `risk-${index}`),
      assessment_token: "x".repeat(300),
    });
    expect(tooMany).toMatchObject({ kind: "problem" });
    expect(tooMany).not.toHaveProperty("risks", expect.anything());
    expect(tooMany).not.toHaveProperty("assessmentToken", expect.anything());
  });

  it("localizes every typed storage refusal in both languages", async () => {
    const en = await translator("en");
    const zh = await translator("zh");
    for (const type of [
      "storage/assessment-stale",
      "storage/unsupported-filesystem",
      "storage/not-a-mounted-volume",
      "storage/observation-unknown",
      "storage/permission-denied",
      "storage/materialization-required",
    ]) {
      const value = normalizeProblem({
        type: `https://lumilio.org/problems/${type}`,
        status: 409,
        instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      });
      const english = localizeProblem(value, en, "fallback");
      const chinese = localizeProblem(value, zh, "fallback");
      expect(english, type).not.toBe("fallback");
      expect(chinese, type).not.toBe("fallback");
      expect(chinese, type).not.toBe(english);
    }
  });
  it("localizes a withheld Repository action by its first blocker and keeps the codes bounded", async () => {
    const value = normalizeProblem({
      type: "https://lumilio.org/problems/storage/action-unavailable",
      status: 409,
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      action: "rename",
      blockers: ["primary_protected"],
      alternatives: ["default_configuration"],
      detail: "INJECTED /Volumes/secret/path",
    });
    expect(value).toMatchObject({
      kind: "problem",
      action: "rename",
      blockers: ["primary_protected"],
      alternatives: ["default_configuration"],
    });
    expect(localizeProblem(value, await translator("en"), "Rename failed.")).toBe(
      "The Primary Repository follows the Default Storage Location. Change it through the storage configuration instead.",
    );
    expect(localizeProblem(value, await translator("zh"), "重命名失败。")).toBe(
      "主资源库跟随默认存储位置。请改为通过存储配置进行更改。",
    );

    const unknownBlocker = normalizeProblem({
      type: "https://lumilio.org/problems/storage/action-unavailable",
      status: 409,
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      action: "detach",
      blockers: ["<script>"],
    });
    expect(localizeProblem(unknownBlocker, await translator("en"), "Detach failed.")).toBe(
      "This action is not available for the Repository right now.",
    );

    const oversized = normalizeProblem({
      type: "https://lumilio.org/problems/storage/action-unavailable",
      status: 409,
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      action: "x".repeat(65),
      blockers: Array.from({ length: 17 }, () => "repository_busy"),
    });
    expect(oversized).toMatchObject({ kind: "problem" });
    expect((oversized as { action?: string }).action).toBeUndefined();
    expect((oversized as { blockers?: string[] }).blockers).toBeUndefined();
  });

  it("localizes the typed Repository command refusals in both languages", async () => {
    const cases: Array<[string, string, string]> = [
      [
        "https://lumilio.org/problems/repository/busy",
        "A storage command is working on this Repository right now. Try again in a moment.",
        "一项存储命令正在处理此资源库。请稍后重试。",
      ],
      [
        "https://lumilio.org/problems/storage/busy",
        "Another storage command is still working on this Repository. Wait for it to finish, then try again.",
        "另一项存储命令仍在处理此资源库。请等待其完成后重试。",
      ],
      [
        "https://lumilio.org/problems/storage/ownership-unavailable",
        "Another Lumilio process owns this Repository folder. Stop it, then try again.",
        "另一个 Lumilio 进程占用着此资源库文件夹。请先停止它，然后重试。",
      ],
      [
        "https://lumilio.org/problems/storage/identity-mismatch",
        "The folder holds a different Repository than the one you chose. Nothing was changed.",
        "该文件夹中的资源库与你选择的不同。未做任何更改。",
      ],
      [
        "https://lumilio.org/problems/storage/original-online",
        "This Repository is still available at its registered location, so there is nothing to reconnect.",
        "该资源库仍在其登记位置可用，无需重新连接。",
      ],
      [
        "https://lumilio.org/problems/storage/recovery-required",
        "An interrupted storage operation on this Repository must be recovered first. Check its recovery inventory on the Storage page, then try again.",
        "此资源库上有一项被中断的存储操作需要先完成恢复。请在存储页面查看其恢复清单，然后重试。",
      ],
      [
        "https://lumilio.org/problems/storage/layout-obstructed",
        "A file or a denied folder sits where a Repository folder belongs, so the layout was not repaired. Move it out of the way and review again; nothing was changed.",
        "本应是资源库文件夹的位置被一个文件或无法访问的文件夹占据，因此未修复布局。请把它移开后重新检查；未做任何更改。",
      ],
      [
        "https://lumilio.org/problems/storage/volume-unqualified",
        "Lumilio could not determine how this disk compares file names, or folders inside the tree follow different rules, so the Repository was not placed there. Nothing was changed.",
        "Lumilio 无法确定此磁盘比较文件名的规则，或该目录树内的文件夹遵循不同的规则，因此未将资源库放置于此。未做任何更改。",
      ],
      [
        "https://lumilio.org/problems/storage/name-collision",
        "This disk cannot tell some of the Repository's file names apart (they differ only by case or accent form), so the reconnect was refused before anything changed. Rename one of each pair on the original disk, or choose a disk that distinguishes them.",
        "此磁盘无法区分资源库中的部分文件名（它们仅在大小写或重音拼写形式上不同），因此在任何更改发生前已拒绝重新连接。请在原磁盘上重命名每对中的一个文件，或选择能够区分它们的磁盘。",
      ],
    ];
    for (const [type, en, zh] of cases) {
      const value = normalizeProblem({
        type,
        status: 409,
        instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      });
      expect(localizeProblem(value, await translator("en"), "fallback")).toBe(en);
      expect(localizeProblem(value, await translator("zh"), "回退")).toBe(zh);
    }
  });
});
