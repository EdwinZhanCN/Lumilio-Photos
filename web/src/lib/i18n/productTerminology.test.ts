import { describe, expect, it } from "vite-plus/test";
import en from "@/locales/en/translation.json";
import zh from "@/locales/zh/translation.json";

function translationValues(value: unknown): string[] {
  if (typeof value === "string") return [value];
  if (!value || typeof value !== "object") return [];
  return Object.values(value).flatMap(translationValues);
}

describe("canonical product terminology", () => {
  it("keeps Asset lifecycle terms canonical", () => {
    expect(en.assets.lifecycle.missing).toBe("Missing");
    expect(zh.assets.lifecycle.missing).toBe("缺失");
    expect(en.assets.trash.title).toBe("Trash");
    expect(zh.assets.trash.title).toBe("回收站");
    expect(en.assets.lifecycle.deletePermanently).toBe("Delete permanently");
    expect(zh.assets.lifecycle.deletePermanently).toBe("永久删除");
    expect(en.assets.lifecycle.removeMissing).toBe("Remove missing items");
    expect(zh.assets.lifecycle.removeMissing).toBe("移除缺失项");
  });
  it("names the navigation entries with the registered terms", () => {
    expect(en.shell.nav.assets).toBe("Assets");
    expect(zh.shell.nav.assets).toBe("资源");
    expect(en.shell.nav.favourites).toBe("Favourites");
    expect(zh.shell.nav.favourites).toBe("收藏");
    expect(en.shell.nav.trash).toBe("Trash");
    expect(zh.shell.nav.trash).toBe("回收站");
    // 资源库 names a Repository; no navigation label may use it for Assets.
    expect(zh.shell.nav.assets).not.toBe("资源库");
    expect(zh.shell.status.processing_other).toContain("资源");
  });

  it("does not expose Library as a Repository synonym", () => {
    const violations = translationValues(en).filter((value) => /\blibrar(?:y|ies)\b/i.test(value));
    expect(violations).toEqual([]);
  });

  it("does not expose 仓库 or 图库 as a 资源库 synonym", () => {
    const violations = translationValues(zh).filter(
      (value) => /仓库|图库/.test(value) && value !== "打开项目仓库",
    );
    expect(violations).toEqual([]);
  });

  it("keeps the Storage Location and Repository hierarchy explicit", () => {
    expect(en.storagePanel.emptyLocationFacts).toBe(
      "Registered Storage Location with no Repositories. Detaching removes the registration only; nothing on disk is deleted.",
    );
    expect(zh.storagePanel.emptyLocationFacts).toBe(
      "已注册的存储位置，尚无资源库。移除注册仅取消登记，不会删除磁盘上的任何内容。",
    );
    expect(en.productTerms.defaultStorageLocation).toBe("Default Storage Location");
    expect(zh.productTerms.defaultStorageLocation).toBe("默认存储位置");
    expect(en.productTerms.primaryRepository).toBe("Primary Repository");
    expect(zh.productTerms.primaryRepository).toBe("主资源库");
    expect(en.auth.primaryRepository.storageLocation).toBe("Default Storage Location");
    expect(zh.auth.primaryRepository.storageLocation).toBe("默认存储位置");

    const englishViolations = translationValues(en).filter((value) =>
      /\b(?:storage|repository) roots?\b/i.test(value),
    );
    const englishCaseViolations = translationValues(en).filter((value) => {
      const copy = value.replace(/\{\{[^}]+\}\}/g, "");
      return /\b(?:storage locations?|repositories?)\b/.test(copy);
    });
    const chineseViolations = translationValues(zh).filter((value) =>
      /存储根目录|存储根|资源库根/.test(value),
    );
    expect(englishViolations).toEqual([]);
    expect(englishCaseViolations).toEqual([]);
    expect(chineseViolations).toEqual([]);
  });

  it("keeps Music vocabulary separate from storage and mixed-media Albums", () => {
    expect(en.music.title).toBe("Music");
    expect(zh.music.title).toBe("音乐");
    expect(en.music.album.label).toBe("Music Album");
    expect(zh.music.album.label).toBe("音乐专辑");
    expect(en.music.fields.artist).toBe("Track artist");
    expect(zh.music.fields.artist).toBe("曲目艺人");
    expect(en.music.playlists.create).toBe("Create playlist");
    expect(zh.music.playlists.create).toBe("创建歌单");

    const storageSynonymViolations = translationValues(en).filter((value) =>
      /\bmusic library\b/i.test(value),
    );
    expect(storageSynonymViolations).toEqual([]);
  });

  it("keeps all four Lumen capability labels canonical", () => {
    const englishLabels = new Set(translationValues(en));
    const chineseLabels = new Set(translationValues(zh));
    for (const label of [
      "Image Semantic Analysis",
      "Person Recognition",
      "OCR Text Recognition",
      "BioCLIP Species Recognition",
    ]) {
      expect(englishLabels.has(label), label).toBe(true);
    }
    for (const label of ["图像语义分析", "人物识别", "OCR文字识别", "BioCLIP物种识别"]) {
      expect(chineseLabels.has(label), label).toBe(true);
    }
    for (const forbidden of ["Semantic Search", "Face Recognition", "OCR", "Species Recognition"]) {
      expect(englishLabels.has(forbidden), forbidden).toBe(false);
    }
    for (const forbidden of ["语义搜索", "人脸识别", "物种识别"]) {
      expect(chineseLabels.has(forbidden), forbidden).toBe(false);
    }
  });

  it("keeps repository removal safety copy explicit in both languages", () => {
    expect(en.manage.repositories.removeSafetyWarning).toBe(
      "Files on disk will be preserved, with their ratings, likes and tags, which come back if you reopen this Repository. Albums, People, Events and share links live only in the Lumilio catalog and do not come back.",
    );
    // The destructive button is labelled verb plus object (lumilio-ui selection matrix).
    expect(en.manage.repositories.removeAction).toBe("Remove {{name}}");
    expect(en.manage.repositories.removeConfirmationLabel).toBe('Type "{{name}}" to confirm');
    expect(zh.manage.repositories.removeSafetyWarning).toBe(
      "磁盘中的文件将保留，连同其评分、喜欢和标签，重新打开此资源库时会恢复。相册、人物、事件和分享链接只保存在流明集目录中，不会恢复。",
    );
    expect(zh.manage.repositories.removeAction).toBe("移除 {{name}}");
    expect(zh.manage.repositories.removeConfirmationLabel).toBe("输入“{{name}}”以确认");
  });
});
