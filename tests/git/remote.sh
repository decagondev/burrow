#!/bin/sh
# remote.sh - git against a server elsewhere (W34-S02, make git-smoke): the
# same POSIX shell script on the host and on Burrow (busybox ash), whose
# "git: " lines are compared (tests/git/compare.py). It clones list.sh's
# pub.git over HTTPS (git's dumb HTTP through libcurl and mbedTLS) and over
# ssh (GIT_SSH, a wrapper around dbclient the caller writes), commits in the
# ssh clone, diffs, pushes back over ssh and asks the server for the result.
# Authors and dates are fixed, so the commit pushed has the same name
# wherever this runs; the host checks the repository it was pushed to.
# Prints no URL or path, so the host's lines and Burrow's can match. Never
# writes outside <work-dir> (and the ssh server's repository).
#
# Usage: tests/git/remote.sh <work-dir> <https-url-of-pub.git> <ssh-host:path-of-a-copy>
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md.
set -e
W="${1:?usage: remote.sh <work-dir> <https-url> <ssh-spec>}"
HTTPS="${2:?no https url}"
SSH="${3:?no ssh repository}"
rm -rf "$W" && mkdir -p "$W" && cd "$W"
W="$(pwd)"
export GIT_AUTHOR_NAME="Burrow Dev" GIT_AUTHOR_EMAIL="dev@burrow.invalid"
export GIT_COMMITTER_NAME="Burrow Dev" GIT_COMMITTER_EMAIL="dev@burrow.invalid"
export HOME="$W/home" GIT_CONFIG_NOSYSTEM=1 TZ=UTC
export GIT_AUTHOR_DATE="2026-11-26T12:08:00Z" GIT_COMMITTER_DATE="2026-11-26T12:08:00Z"
mkdir -p "$HOME"
git config --global init.defaultBranch main
git config --global core.autocrlf false

# HTTPS: the server's certificate is the test CA's (GIT_SSL_CAINFO).
git clone -q "$HTTPS" over-https
echo "git: https clone main is $(git -C over-https rev-parse main)"
echo "git: https clone has $(git -C over-https rev-list --count main) commits, $(git -C over-https ls-files | wc -l | tr -d ' ') files"
git -C over-https fsck --no-progress && echo "git: https clone fsck clean"

# ssh: clone, commit, diff, push, and ask the server.
git clone -q "$SSH" over-ssh
cd over-ssh
echo "git: ssh clone main is $(git rev-parse main)"
printf 'from burrow over ssh\n' > ssh.txt
sed 's/two/TWO/' a.txt > a.new && mv a.new a.txt
git add ssh.txt a.txt
git commit -q -m "over ssh: ssh.txt, TWO"
git diff HEAD~1 --stat
git diff HEAD~1 -- a.txt | grep '^[-+][^-+]'
git push -q origin main
echo "git: pushed main is $(git rev-parse main)"
echo "git: server main is $(git ls-remote origin refs/heads/main | cut -f1)"
git fetch -q origin && echo "git: fetch after push is $(git rev-parse origin/main)"
echo "git: remote done"
