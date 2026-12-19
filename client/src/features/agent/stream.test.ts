// The SSE splitting the Agent stream relies on: events across chunk borders,
// multi-line data, comments and CRLF.
import { expect, test } from "nsh/test";
import { sseParser } from "./stream";

test("events are split across chunks, with multi-line data, comments and CRLF", () => {
  const seen: string[] = [];
  const parser = sseParser((event, data) => seen.push(`${event}|${data}`));
  parser.push("event: session_info\ndata: {\"a\"");
  parser.push(":1}\n\n: heartbeat\n\nevent: message\r\ndata: one\r\ndata: two\r\n\r\n");
  parser.push("data: tail");
  parser.end();
  expect(seen).toEqual(['session_info|{"a":1}', "message|one\ntwo", "message|tail"]);
});
