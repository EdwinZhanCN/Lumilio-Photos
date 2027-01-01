import { expect, test } from "nsh/test";
import { session } from "../../lib/session";
import { localServer } from "../connection/local";
import { shareUrls } from "./api";

test("a share link names this computer in the local network while its Server is shared there", () => {
  expect(shareUrls.publicShareUrl("t")).toBe(`${session.origin}/s/t`);
  localServer.set({ settings: { lan: true, lumenNodes: [] }, storage: "/p", shared: "http://192.168.1.5:6680" });
  expect(shareUrls.publicShareUrl("t")).toBe("http://192.168.1.5:6680/s/t");
  localServer.set(null);
});
