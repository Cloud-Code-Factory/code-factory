import { useLayoutEffect, useRef, useState } from "react";
import { errorMessage } from "./Pending";

// followPoll is how long after one read's answer the next is sent (tests make it quicker).
export const followPoll = { ms: 1000 };

// READ_SECONDS is how long a read may take before it counts as failed: over a connection that died it may never be answered.
const READ_SECONDS = 30;

// Followed is something the server runs on a machine until it ends: how to read it, and how to tell that it still runs.
export interface Followed<T> {
  read: () => Promise<T>;
  running: (t: T) => boolean;
  // takesOn is whether one found when first shown, that nothing here started, is followed or shown. None is looked for without it.
  takesOn?: (t: T) => boolean;
  // onEnd runs once as it ends, on a read or a call. The end shows after it, also when it fails; not when it forgets.
  onEnd?: (t: T) => Promise<unknown> | void;
}

// Follow is how the thing followed stands, and what can be done about it. act, setProblem and forget stay the same functions.
export interface Follow<T> {
  state: T | null; // as last shown, also once ended; null with none
  running: boolean;
  ending: boolean; // it has ended, which shows once onEnd is done: there is nothing left to cancel
  problem: string | null; // why what the operator did last was refused, or else why the last read failed
  // act makes a call the operator asked for and resolves whether it worked, once an end it brought is shown. What it answers
  // is followed; null (a dismissal) shows none, unless another came meanwhile; nothing leaves what is shown. Its refusal is
  // the problem until the next act.
  act: (call: () => Promise<T | null | void>) => Promise<boolean>;
  setProblem: (problem: string | null) => void; // a refusal of the user's own, or none
  forget: () => void; // shows none, whatever is still answered
}

interface View<T> {
  state: T | null;
  ending: boolean;
  refusal: string | null;
  failure: string | null; // of the last read
}

const BLANK = { state: null, ending: false, refusal: null, failure: null };

// useFollow follows one thing the server runs: it is read again until it ends, one read at a time, and an answer to what was
// asked before the operator acted, forgot it, or the page moved on is dropped. key says which one it is (its machine,
// say): another key starts anew.
export function useFollow<T extends object>(key: string, followed: Followed<T>): Follow<T> {
  const latest = useRef(followed);
  latest.current = followed;
  const [shown, setShown] = useState<{ key: string; view: View<T> } | null>(null);
  const follower = useRef<ReturnType<typeof startFollower<T>>>(undefined);
  // A layout effect, so that a click as soon as it shows finds it.
  useLayoutEffect(() => {
    const f = startFollower<T>(
      () => latest.current,
      (view) => setShown({ key, view }),
    );
    follower.current = f;
    return () => {
      f.close();
      setShown(null);
    };
  }, [key]);
  const [actions] = useState(() => ({
    act: (call: () => Promise<T | null | void>) => follower.current!.act(call),
    setProblem: (problem: string | null) => follower.current!.setProblem(problem),
    forget: () => follower.current!.forget(),
  }));
  const { state, ending, refusal, failure }: View<T> = shown?.key === key ? shown.view : BLANK;
  return { state, running: state !== null && followed.running(state), ending, problem: refusal ?? failure, ...actions };
}

// startFollower is useFollow for one key, from when it is shown until close.
function startFollower<T extends object>(followed: () => Followed<T>, show: (view: View<T>) => void) {
  let view: View<T> = BLANK;
  let closed = false;
  let life = 0; // a call sent in an earlier one, before a forget or close, is dropped
  let turn = 0; // a read sent in an earlier one, before an act, a forget or close, is dropped
  let reading = false;
  let calls = 0; // acts not answered yet: nothing is read meanwhile
  let sent = 0; // acts so far, which numbers them
  let answered = 0; // the latest act whose answer was taken: a late answer to one before it is dropped
  let endShown = 0; // the latest act when an end last showed: one up to it that answers an end means that same end
  let looked = followed().takesOn === undefined; // whether one to take on was looked for
  let ending: Promise<void> | null = null; // onEnd running, until the end shows
  let timer: ReturnType<typeof setTimeout> | undefined;

  const set = (change: Partial<View<T>>) => {
    if (closed) return;
    view = { ...view, ...change };
    show(view);
  };

  // next reads again, when it is time to: the one place a read is sent from.
  const next = () => {
    clearTimeout(timer);
    if (closed || reading || calls > 0 || ending) return;
    if (view.state === null) {
      if (!looked) void look();
    } else if (followed().running(view.state)) {
      timer = setTimeout(() => void poll(), followPoll.ms);
    }
  };

  // read sends a read, and gives its answer or failure to one of the two unless it is dropped. The next waits for its answer
  // all the same, or until it is given up on, so there are never two waited for.
  const read = async (onAnswer: (t: T) => void, onFailure: (err: unknown) => void) => {
    const mine = turn;
    reading = true;
    let giveUp: ReturnType<typeof setTimeout> | undefined;
    const silence = new Promise<never>((_, reject) => {
      giveUp = setTimeout(() => reject(new Error(`No answer in ${READ_SECONDS} seconds.`)), READ_SECONDS * 1000);
    });
    try {
      const t = await Promise.race([followed().read(), silence]);
      if (mine === turn) onAnswer(t);
    } catch (err: unknown) {
      if (mine === turn) onFailure(err);
    }
    clearTimeout(giveUp);
    reading = false;
    next();
  };
  const poll = () => read((t) => void take(t), (err) => set({ failure: errorMessage(err) }));
  const look = () =>
    read(
      (t) => {
        looked = true;
        if (followed().takesOn?.(t)) set({ state: t });
      },
      () => (looked = true), // the operator can still start or rejoin it
    );

  // take shows an answer: at once while it runs, and an end once onEnd is done. An end that comes while another is handled
  // is the same one, and so is one an act sent before the end showed is answered with (act).
  const take = (t: T, act?: number): Promise<void> => {
    if (followed().running(t)) {
      ending = null;
      set({ state: t, ending: false, failure: null });
      return Promise.resolve();
    }
    if (act !== undefined && act <= endShown) {
      set({ state: t, failure: null });
      return Promise.resolve();
    }
    set({ ending: true, failure: null });
    if (ending) return ending;
    const mine = Promise.resolve()
      .then(() => followed().onEnd?.(t))
      .catch(() => {})
      .then(() => {
        if (ending !== mine) return;
        ending = null;
        endShown = sent;
        set({ state: t, ending: false });
      });
    ending = mine;
    return mine;
  };

  // none shows none, and looks for none again.
  const none = () => {
    looked = true;
    ending = null;
    set({ state: null, ending: false, failure: null });
  };

  const act = async (call: () => Promise<T | null | void>): Promise<boolean> => {
    const mine = life;
    const number = ++sent;
    const late = () => mine !== life || number < answered;
    turn++;
    calls++;
    clearTimeout(timer);
    set({ refusal: null });
    let worked = false;
    let ended: Promise<void> | undefined;
    try {
      const answer = await call();
      worked = true;
      if (answer !== undefined && !late()) {
        answered = number;
        if (answer) ended = take(answer, number);
        else none();
      }
    } catch (err: unknown) {
      if (!late()) set({ refusal: errorMessage(err) });
    }
    calls--;
    next();
    await ended;
    return worked;
  };

  const drop = () => {
    life++;
    turn++;
    clearTimeout(timer);
  };
  next();
  return {
    act,
    setProblem: (refusal: string | null) => set({ refusal }),
    forget: () => {
      drop();
      none();
    },
    close: () => {
      drop();
      ending = null;
      closed = true;
    },
  };
}
