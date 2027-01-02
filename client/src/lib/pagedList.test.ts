import { expect, test } from "nsh/test";
import { byOffset, createPagedList } from "./pagedList";

/** A list over `held`, whose reads the test answers in turn. */
function setup(held: number[]) {
  const state = { held, down: false };
  const asked: string[] = [];
  const waiting: (() => void)[] = [];
  const list = createPagedList({
    size: 60,
    read: byOffset(async (offset, limit) => {
      asked.push(`${offset}+${limit}`);
      await new Promise<void>((resolve) => waiting.push(resolve));
      if (state.down) throw new Error("down");
      return { items: state.held.slice(offset, offset + limit), total: state.held.length };
    }),
    key: (item) => item,
    failed: () => "failed",
  });
  /** Answers what is asked, and what that asks in turn, up to `count` reads. */
  const answer = async (count = Infinity) => {
    for (let i = 0; i < 20; i++) await Promise.resolve();
    while (count-- > 0 && waiting.length > 0) {
      waiting.shift()!();
      for (let i = 0; i < 20; i++) await Promise.resolve();
    }
  };
  return { state, asked, list, answer };
}
const numbers = (count: number, from = 0) => Array.from({ length: count }, (_, i) => from + i);

test("reads again all that is loaded, in requests the Server takes", async () => {
  const { state, asked, list, answer } = setup(numbers(300));
  void list.start();
  await answer();
  void list.more();
  await answer();
  void list.more();
  await answer();
  expect(list.items()?.length).toBe(180);
  state.held = [999, ...state.held];
  asked.length = 0;
  void list.again();
  await answer();
  expect(asked).toEqual(["0+100", "100+80"]);
  expect(list.items()).toEqual([999, ...numbers(179)]);
  expect(list.hasMore()).toBe(true);
});

test("the next page comes, whether it was on its way or asked for while reading again", async () => {
  const { list, answer } = setup(numbers(300));
  void list.start();
  await answer();
  void list.more();
  void list.again();
  await answer();
  expect(list.items()).toEqual(numbers(120));
  void list.again();
  void list.more();
  expect(list.moreStatus()).toBe("pending");
  await answer();
  expect(list.items()).toEqual(numbers(180));
  expect(list.moreStatus()).toBe("idle");
});

test("a next page that failed comes after all is read again, and what moved between two requests comes once", async () => {
  const { state, list, answer } = setup(numbers(300));
  void list.start();
  await answer();
  state.down = true;
  void list.more();
  await answer();
  state.down = false;
  void list.again();
  await answer();
  expect(list.items()).toEqual(numbers(120));
  void list.again();
  await answer(1);
  state.held = [999, ...state.held];
  await answer();
  expect(list.items()).toEqual(numbers(119));
});

test("what is added to a list loaded to its end comes too", async () => {
  const { state, asked, list, answer } = setup(numbers(100));
  void list.start();
  await answer();
  void list.more();
  await answer();
  expect(list.hasMore()).toBe(false);
  asked.length = 0;
  void list.again();
  await answer();
  expect(asked).toEqual(["0+100"]);
  state.held = numbers(101);
  void list.again();
  await answer();
  expect(list.items()).toEqual(numbers(101));
});

test("a failure to read again changes nothing; another query's or the next page's says so", async () => {
  const { state, list, answer } = setup(numbers(300));
  void list.start();
  await answer();
  state.down = true;
  void list.again();
  await answer();
  expect(list.status()).toBe("ready");
  expect(list.items()?.length).toBe(60);
  void list.more();
  await answer();
  expect(list.moreStatus()).toBe("error");
  void list.start();
  await answer();
  expect([list.status(), list.failure()]).toEqual(["error", "failed"]);
  state.down = false;
  void list.again();
  await answer();
  expect([list.status(), list.failure(), list.moreStatus()]).toEqual(["ready", "", "idle"]);
});
