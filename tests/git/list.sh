#!/bin/sh
# list.sh - git's list (W34-S01): the same POSIX shell script on the host
# (under strace, for the census: make git-census) and on Burrow (busybox
# ash, W34-S02), whose outputs are compared line by line. It uses git from
# PATH, works in <work-dir>, and prints what git prints plus one "git: ..."
# line per check. Authors and dates are fixed, so every object's name is
# the same wherever it runs. With a URL that serves <work-dir>'s parent
# directory over plain HTTP it also clones over git's dumb HTTP. Never
# writes outside <work-dir>.
#
# Usage: tests/git/list.sh <work-dir> [http-url-of-work-dirs-parent]
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md.
set -e
W="${1:?usage: list.sh <work-dir> [url]}"
URL="${2:-}"
rm -rf "$W" && mkdir -p "$W" && cd "$W"
W="$(pwd)"
export GIT_AUTHOR_NAME="Burrow Dev" GIT_AUTHOR_EMAIL="dev@burrow.invalid"
export GIT_COMMITTER_NAME="Burrow Dev" GIT_COMMITTER_EMAIL="dev@burrow.invalid"
export HOME="$W/home" GIT_CONFIG_NOSYSTEM=1 TZ=UTC
mkdir -p "$HOME"
at() { # n: commit n's dates
  export GIT_AUTHOR_DATE="2026-11-25T12:0$1:00Z" GIT_COMMITTER_DATE="2026-11-25T12:0$1:00Z"
}

# A repository: init, add, commit, log.
git init -q -b main repo
cd repo
git config core.autocrlf false
printf 'one\ntwo\nthree\n' > a.txt
mkdir -p src && printf 'int main(void) { return 0; }\n' > src/main.c
git add a.txt src/main.c
at 1; git commit -q -m "first: a.txt and main.c"
printf 'one\ntwo\nthree\nfour\n' > a.txt
git status --porcelain
git diff --stat
git commit -q -a -m "second: four"
at 2; git commit -q --amend -m "second: four, amended"
git log --oneline
echo "git: log has $(git rev-list --count HEAD) commits"

# Branches and a merge.
git branch feature
git switch -q feature
printf 'more\n' > b.txt && git add b.txt
at 3; git commit -q -m "feature: b.txt"
git switch -q main
sed 's/one/ONE/' a.txt > a.new && mv a.new a.txt
at 4; git commit -q -a -m "main: ONE"
at 5; git merge -q --no-ff -m "merge feature" feature
git log --oneline --graph
git diff HEAD~1 --name-status
git tag -a v1 -m "version one"
git describe
git show --stat --format='%H %s' v1 | head -4
git grep -n two
git blame -s a.txt

# Many small writes: a hundred files in ten commits, then gc packs them.
i=0
while [ $i -lt 10 ]; do
  j=0
  while [ $j -lt 10 ]; do echo "file $i $j" > "f$i$j.txt"; j=$((j + 1)); done
  git add .
  at 6; git commit -q -m "files $i"
  i=$((i + 1))
done
echo "git: $(git count-objects | cut -d' ' -f1) loose objects before gc"
git gc -q
git count-objects -v | grep -E '^(count|in-pack|packs):'
git fsck --no-progress && echo "git: fsck clean"

# Clones: a bare one over file://, a working one from it, a push back.
cd "$W"
git clone -q --bare "file://$W/repo" pub.git
git clone -q pub.git work
cd work
echo "pushed" > c.txt && git add c.txt
at 7; git commit -q -m "from work"
git push -q origin main
cd "$W"
echo "git: pub.git main is $(git -C pub.git rev-parse main)"
echo "git: work main is $(git -C work rev-parse main)"
git -C pub.git update-server-info

# Dumb HTTP: libcurl, git-remote-http.
if [ -n "$URL" ]; then
  git clone -q "$URL/$(basename "$W")/pub.git" http-clone
  echo "git: http clone main is $(git -C http-clone rev-parse main)"
  git -C http-clone log --oneline -3
fi
echo "git: list done"
