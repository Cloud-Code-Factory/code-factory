import { createContext, useContext } from "react";
import type { RepoState } from "./api";

// CloningRepos is the repos, by name, whose clone a start on the Mac is making now. A start there waits for it, for
// minutes maybe, so its button says Cloning… in place of what it says as it starts. Around the parts of the page that
// start on a worker, it leaves their repo out.
export const CloningRepos = createContext<readonly string[]>([]);

// cloningIn is which of repos those are.
export const cloningIn = (repos: RepoState[]): string[] => repos.filter((r) => r.cloning).map((r) => r.name);

// useStartWords is what a start's button in repo says while it runs: words, or that it is cloning.
export function useStartWords(repo: string, words: string): string {
  return useContext(CloningRepos).includes(repo) ? "Cloning…" : words;
}
