import { act, renderHook } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type Followed, followPoll, useFollow } from "./follow";

interface Run {
  phase: "running" | "ended" | "";
  output?: string;
}
const running = (output?: string): Run => ({ phase: "running", output });
const ended = (output?: string): Run => ({ phase: "ended", output });

// held is a call that stays unanswered until answer or fail.
function held<T>() {
  let answer!: (t: T) => void;
  let fail!: (err: Error) => void;
  const promise = new Promise<T>((resolve, reject) => {
    answer = resolve;
    fail = reject;
  });
  return { promise, answer, fail };
}

// follow shows the module at machine "box", following what read answers.
function follow(read: () => Promise<Run>, more: Partial<Followed<Run>> = {}, options: { wrapper?: typeof StrictMode } = {}) {
  const followed: Followed<Run> = { read, running: (r) => r.phase === "running", ...more };
  return renderHook(({ key }) => useFollow(key, followed), { initialProps: { key: "box" }, ...options });
}

// pass lets ms go by, and whatever was answered meanwhile arrive.
const pass = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));

beforeEach(() => {
  vi.useFakeTimers();
  followPoll.ms = 1000;
});
afterEach(() => {
  vi.useRealTimers();
});

describe("taking one on when first shown", () => {
  const takesOn = (r: Run) => r.phase === "running" || r.output === "why it failed";

  it("follows one under way", async () => {
    const read = vi.fn(async () => running("a"));
    const { result } = follow(read, { takesOn });
    await pass();
    expect(result.current).toMatchObject({ state: running("a"), running: true, problem: null });
    await pass(1000);
    expect(read).toHaveBeenCalledTimes(2);
  });

  it("shows an ended one that is wanted, without handling its end or reading it again", async () => {
    const read = vi.fn(async () => ended("why it failed"));
    const onEnd = vi.fn();
    const { result } = follow(read, { takesOn, onEnd });
    await pass(5000);
    expect(result.current).toMatchObject({ state: ended("why it failed"), running: false });
    expect(onEnd).not.toHaveBeenCalled();
    expect(read).toHaveBeenCalledTimes(1);
  });

  it("shows none that isn't wanted, or that can't be read", async () => {
    const other = follow(async () => ended("long ago"), { takesOn });
    const failing = follow(async () => Promise.reject(new Error("no answer")), { takesOn });
    await pass();
    expect(other.result.current).toMatchObject({ state: null, problem: null });
    expect(failing.result.current).toMatchObject({ state: null, problem: null });
  });

  it("looks for none without takesOn", async () => {
    const read = vi.fn(async () => running());
    const { result } = follow(read);
    await pass(5000);
    expect(read).not.toHaveBeenCalled();
    expect(result.current.state).toBeNull();
  });

  it("doesn't put one over what the operator started meanwhile", async () => {
    const old = held<Run>();
    const read = vi.fn(async () => running("mine")).mockReturnValueOnce(old.promise);
    const { result } = follow(read, { takesOn });
    await act(() => result.current.act(async () => running("mine")));
    old.answer(ended("why it failed"));
    await pass();
    expect(result.current.state).toEqual(running("mine"));
    await pass(1000);
    expect(read).toHaveBeenCalledTimes(2);
  });

  it("looks again when the start that came between was refused", async () => {
    const old = held<Run>();
    const read = vi.fn(async () => running("now")).mockReturnValueOnce(old.promise);
    const { result } = follow(read, { takesOn });
    await act(() => result.current.act(() => Promise.reject(new Error("one is running"))));
    old.answer(running("then"));
    await pass();
    expect(result.current).toMatchObject({ state: running("now"), problem: "one is running" });
  });
});

describe("reading it", () => {
  it("sends one read at a time, the next timed from the last one's answer", async () => {
    const slow = held<Run>();
    const read = vi.fn(async () => running("later")).mockReturnValueOnce(slow.promise);
    const { result } = follow(read);
    await act(() => result.current.act(async () => running()));
    await pass(999);
    expect(read).not.toHaveBeenCalled();
    await pass(1);
    expect(read).toHaveBeenCalledTimes(1);
    await pass(10_000);
    expect(read).toHaveBeenCalledTimes(1);
    slow.answer(running("slow"));
    await pass(999);
    expect(result.current.state).toEqual(running("slow"));
    expect(read).toHaveBeenCalledTimes(1);
    await pass(1);
    expect(read).toHaveBeenCalledTimes(2);
  });

  it("gives up on a read that never answers, says so, and reads again", async () => {
    const [never, read] = [held<Run>(), vi.fn(async () => running("back"))];
    read.mockReturnValueOnce(never.promise);
    const { result } = follow(read);
    await act(() => result.current.act(async () => running("before")));
    await pass(1000 + 29_999);
    expect(result.current.problem).toBeNull();
    await pass(1);
    expect(result.current).toMatchObject({ state: running("before"), problem: "No answer in 30 seconds." });
    expect(read).toHaveBeenCalledTimes(1);
    never.answer(ended("late"));
    await pass(1000);
    expect(read).toHaveBeenCalledTimes(2);
    expect(result.current).toMatchObject({ state: running("back"), problem: null });
  });

  it("shows a failure while reads go on failing, until one works", async () => {
    let down = true;
    const read = vi.fn(async () => {
      if (down) throw new Error("the connection dropped");
      return running("back");
    });
    const { result } = follow(read);
    await act(() => result.current.act(async () => running("before")));
    await pass(3000);
    expect(read).toHaveBeenCalledTimes(3);
    expect(result.current).toMatchObject({ state: running("before"), running: true, problem: "the connection dropped" });
    down = false;
    await pass(1000);
    expect(result.current).toMatchObject({ state: running("back"), problem: null });
  });
});

describe("a refused call", () => {
  it("says why through good reads, until the operator acts again", async () => {
    const read = vi.fn(async () => running());
    const { result } = follow(read);
    await act(() => result.current.act(async () => running()));
    let worked: boolean | undefined;
    await act(async () => void (worked = await result.current.act(() => Promise.reject(new Error("can't cancel now")))));
    expect(worked).toBe(false);
    await pass(5000);
    expect(read).toHaveBeenCalledTimes(5);
    expect(result.current).toMatchObject({ running: true, problem: "can't cancel now" });

    const again = held<void>();
    act(() => void result.current.act(() => again.promise));
    expect(result.current.problem).toBeNull();
    again.answer();
    await pass();
    expect(result.current).toMatchObject({ running: true, problem: null });
  });

  it("shows over a failed read, which shows once the refusal goes", async () => {
    const { result } = follow(async () => Promise.reject(new Error("the connection dropped")));
    await act(() => result.current.act(async () => running()));
    act(() => result.current.setProblem("check the code"));
    await pass(1000);
    expect(result.current.problem).toBe("check the code");
    act(() => result.current.setProblem(null));
    expect(result.current.problem).toBe("the connection dropped");
  });
});

describe("the end", () => {
  it("is handled once, however slow that is, and shows after it", async () => {
    const after = held<void>();
    const onEnd = vi.fn(() => after.promise);
    const read = vi.fn(async () => ended("all of it"));
    const { result } = follow(read, { onEnd });
    await act(() => result.current.act(async () => running("some")));
    await pass(20_000);
    expect(onEnd).toHaveBeenCalledExactlyOnceWith(ended("all of it"));
    expect(read).toHaveBeenCalledTimes(1);
    expect(result.current).toMatchObject({ state: running("some"), running: true });
    after.answer();
    await pass(20_000);
    expect(result.current).toMatchObject({ state: ended("all of it"), running: false });
    expect(onEnd).toHaveBeenCalledTimes(1);
    expect(read).toHaveBeenCalledTimes(1);
  });

  it("shows all the same when handling it fails", async () => {
    const onEnd = vi.fn(() => Promise.reject(new Error("no workers read")));
    const { result } = follow(async () => ended(), { onEnd });
    await act(() => result.current.act(async () => running()));
    await pass(5000);
    expect(result.current).toMatchObject({ state: ended(), running: false, problem: null });
    expect(onEnd).toHaveBeenCalledTimes(1);
  });

  it("comes at once with a cancel that ends it, which resolves once it shows", async () => {
    const after = held<void>();
    const onEnd = vi.fn(() => after.promise);
    const read = vi.fn(async () => running());
    const { result } = follow(read, { onEnd });
    await act(() => result.current.act(async () => running()));
    const done = vi.fn();
    act(() => void result.current.act(async () => ended("canceled")).then(done));
    await pass(5000);
    expect(onEnd).toHaveBeenCalledTimes(1);
    expect(done).not.toHaveBeenCalled();
    expect(result.current.running).toBe(true);
    after.answer();
    await pass(5000);
    expect(done).toHaveBeenCalledWith(true);
    expect(result.current.state).toEqual(ended("canceled"));
    expect(read).not.toHaveBeenCalled();
  });

  it("is handled once when a cancel is answered while it is handled", async () => {
    const after = held<void>();
    const onEnd = vi.fn(() => after.promise);
    const { result } = follow(async () => ended(), { onEnd });
    await act(() => result.current.act(async () => running()));
    await pass(1000);
    act(() => void result.current.act(async () => ended()));
    await pass();
    after.answer();
    await pass();
    expect(onEnd).toHaveBeenCalledTimes(1);
    expect(result.current.state).toEqual(ended());
  });

  it("is handled once when a cancel sent while it was handled is answered after", async () => {
    const [after, cancel] = [held<void>(), held<Run>()];
    const onEnd = vi.fn(() => after.promise);
    const { result } = follow(async () => ended("read"), { onEnd });
    await act(() => result.current.act(async () => running()));
    expect(result.current.ending).toBe(false);
    await pass(1000);
    expect(result.current).toMatchObject({ running: true, ending: true });
    act(() => void result.current.act(() => cancel.promise));
    after.answer();
    await pass();
    expect(result.current).toMatchObject({ state: ended("read"), ending: false });
    cancel.answer(ended("canceled"));
    await pass(5000);
    expect(onEnd).toHaveBeenCalledTimes(1);
    expect(result.current.state).toEqual(ended("canceled"));
    await act(() => result.current.act(async () => ended("another")));
    expect(onEnd).toHaveBeenCalledTimes(2);
  });

  it("doesn't show when what handles it forgets it", async () => {
    const { result } = follow(async () => ended(), { onEnd: () => result.current.forget() });
    await act(() => result.current.act(async () => running()));
    await pass(5000);
    expect(result.current).toMatchObject({ state: null, running: false });
  });
});

describe("a late answer", () => {
  // reading starts one and leaves its first read unanswered.
  async function reading(more: Partial<Followed<Run>> = {}) {
    const late = held<Run>();
    const read = vi.fn(async () => running("next")).mockReturnValueOnce(late.promise);
    const shown = follow(read, more);
    await act(() => shown.result.current.act(async () => running("mine")));
    await pass(1000);
    expect(read).toHaveBeenCalledTimes(1);
    return { ...shown, late, read };
  }

  it("changes nothing after a cancel", async () => {
    const onEnd = vi.fn();
    const { result, late, read } = await reading({ onEnd });
    await act(() => result.current.act(async () => ended("canceled")));
    late.answer(running("late"));
    await pass(5000);
    expect(result.current.state).toEqual(ended("canceled"));
    expect(onEnd).toHaveBeenCalledTimes(1);
    expect(read).toHaveBeenCalledTimes(1);
  });

  it("holds the next read back after a refused cancel, and is dropped", async () => {
    const { result, late, read } = await reading();
    await act(() => result.current.act(() => Promise.reject(new Error("can't cancel now"))));
    await pass(5000);
    expect(read).toHaveBeenCalledTimes(1);
    late.fail(new Error("the connection dropped"));
    await pass(1000);
    expect(read).toHaveBeenCalledTimes(2);
    expect(result.current).toMatchObject({ state: running("next"), problem: "can't cancel now" });
  });

  it("of a call changes nothing once a later call was answered", async () => {
    const { result } = follow(async () => running("next"));
    await act(() => result.current.act(async () => running("mine")));
    const [code, refused] = [held<Run>(), held<Run>()];
    const worked = vi.fn();
    act(() => void result.current.act(() => code.promise).then(worked));
    act(() => void result.current.act(() => refused.promise));
    await act(() => result.current.act(async () => ended("canceled")));
    code.answer(running("late"));
    refused.fail(new Error("it has ended"));
    await pass(5000);
    expect(worked).toHaveBeenCalledWith(true);
    expect(result.current).toMatchObject({ state: ended("canceled"), running: false, problem: null });
  });

  it("changes nothing after it was forgotten, whether of a read or a call", async () => {
    const onEnd = vi.fn();
    const { result, late, read } = await reading({ onEnd, takesOn: () => true });
    const call = held<Run>();
    act(() => void result.current.act(() => call.promise));
    act(() => result.current.forget());
    late.answer(ended());
    call.answer(running("late"));
    await pass(5000);
    expect(result.current).toMatchObject({ state: null, running: false, problem: null });
    expect(onEnd).not.toHaveBeenCalled();
    expect(read).toHaveBeenCalledTimes(1);
  });

  it("of a dismissal shows none, but not over one started meanwhile, and looks for none again", async () => {
    const read = vi.fn(async () => ended("old"));
    const { result } = follow(read, { takesOn: () => true });
    await pass();
    const [dismissal, start] = [held<null>(), held<Run>()];
    act(() => void result.current.act(() => dismissal.promise));
    act(() => void result.current.act(() => start.promise));
    dismissal.answer(null);
    await pass(5000);
    expect(result.current.state).toBeNull();
    expect(read).toHaveBeenCalledTimes(1);
    start.answer(running("new"));
    await pass();
    expect(result.current.state).toEqual(running("new"));

    const late = held<null>();
    act(() => void result.current.act(() => late.promise));
    await act(() => result.current.act(async () => running("newer")));
    late.answer(null);
    await pass();
    expect(result.current.state).toEqual(running("newer"));
  });

  it("changes nothing after a change of machine, there and back", async () => {
    const { result, rerender, late, read } = await reading();
    const call = held<Run>();
    act(() => void result.current.act(() => call.promise));
    rerender({ key: "other" });
    expect(result.current).toMatchObject({ state: null, problem: null });
    late.answer(running("late"));
    call.fail(new Error("late refusal"));
    await pass(5000);
    expect(result.current).toMatchObject({ state: null, problem: null });
    rerender({ key: "box" });
    expect(result.current.state).toBeNull();
    expect(read).toHaveBeenCalledTimes(1);
  });

  it("does nothing after closing", async () => {
    const onEnd = vi.fn();
    const { result, unmount, late, read } = await reading({ onEnd });
    const call = held<Run>();
    act(() => void result.current.act(() => call.promise));
    unmount();
    late.answer(ended());
    call.answer(ended());
    await pass(5000);
    expect(onEnd).not.toHaveBeenCalled();
    expect(read).toHaveBeenCalledTimes(1);
  });
});

it("follows one in StrictMode, which shows it twice", async () => {
  const { result } = follow(async () => running("a"), { takesOn: () => true }, { wrapper: StrictMode });
  await pass(1000);
  expect(result.current.state).toEqual(running("a"));
});
