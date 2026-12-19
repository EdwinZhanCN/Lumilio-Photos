// Web Locks for the cross-tab refresh. The app holds a lock between two host
// calls, so the browser API stays out of engine-neutral code.
export function createHost() {
  const held = new Map();
  let next = 0;
  return {
    call(name, data) {
      if (name === "locks.acquire") {
        return new Promise((granted, failed) => {
          const id = String(++next);
          navigator.locks
            .request(String(data), { mode: "exclusive" }, () =>
              new Promise((release) => {
                held.set(id, release);
                granted(id);
              }))
            .catch(failed);
        });
      }
      if (name === "locks.release") {
        held.get(String(data))?.();
        held.delete(String(data));
        return null;
      }
      throw new Error("Unknown method " + name);
    },
  };
}
