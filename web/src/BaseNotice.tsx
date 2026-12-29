import type { BlankTerminal, Job } from "./api";

// BaseNotice says what to know about the commit a job's or Claude terminal's branch started at: origin couldn't be
// fetched, or the checkout's local commits were left out; or about a job's Node: the one its repo's .nvmrc asks for
// isn't installed; or why a triage terminal's issue wasn't assigned to you; or why a review terminal isn't on its pull
// request's branch. Information only: it asks for nothing. Nothing without one.
export function BaseNotice({ of }: { of: Job | BlankTerminal }) {
  return of.notice ? <span> {of.notice}</span> : null;
}
