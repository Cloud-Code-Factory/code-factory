# repo-node.sh: puts the node, npm and npx a repo's .nvmrc asks for first on PATH. On the Mac, Code Factory finds them as
# a job's session opens, gives their folder in CODE_FACTORY_REPO_NODE, and names this file in CLAUDE_ENV_FILE: Claude
# Code's Bash tool sources it before each command, after the user's own shell startup files. So a function or an alias
# of theirs, as one that loads nvm on first use, goes too. Sourced by the user's shell: sh, bash or zsh.
if [ -n "${CODE_FACTORY_REPO_NODE:-}" ]; then
	for cf_tool in node npm npx; do
		unalias "$cf_tool" 2>/dev/null || :
		unset -f "$cf_tool" 2>/dev/null || :
	done
	unset cf_tool
	PATH="$CODE_FACTORY_REPO_NODE:$PATH"
	export PATH
fi
