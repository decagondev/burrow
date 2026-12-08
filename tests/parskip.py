"""parskip.py - which of the parallel suite's jobs are unchanged since their
last pass (W46, after S01; docs/05-testing/PARALLEL_SUITE.md, "Skipping
unchanged jobs").

A target's inputs are hashed, never its build outputs: the kernel names the
commit (uname -v), so every image changes with every commit. The inputs are
- the recipes of the target and of every target reached through its
  prerequisites and the $(MAKE) calls in recipes, expanded with the
  Makefile's variables, the commit replaced by a placeholder;
- the files at the leaves of that graph, the ones no rule makes (sources;
  under build/ the things made outside make, a directory by its listing);
- every repository file a recipe names, and the files those name in turn
  (a file under tests/<dir>/ brings the whole directory, a script the
  files it names);
- tests/smoke's own helpers (smoke.sh, sendkeys.py, echocheck.py, ...).
parallel.py adds the CPU count, ACCEL, QEMU_CPU and QEMU's version, and
skips a job whose hash matches its last pass in build/par/passes.json.

What it must never do: let a job that failed, or never passed, be skipped;
read a build output's bytes where the commit could hide in them.
"""
import glob
import hashlib
import json
import os
import re

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CACHE = os.path.join(ROOT, 'build', 'par', 'hashcache.json')
COMMIT_TOKEN = '@COMMIT@'
BIG_BYTES = 64 << 20          # files larger than this are hashed by size and date
VAR_REF = re.compile(r'\$[({]([A-Za-z_][A-Za-z0-9_.-]*)[)}]')
VAR_LINE = re.compile(r'^([A-Za-z_][A-Za-z0-9_.-]*) (?::{1,2}=|=) ?(.*)$')
PATH_TOKEN = re.compile(r'(?<![\w/.~-])((?:tests|scripts|user|initrd|datadisk|kernel|tools|'
                        r'include|nucleus|loader|common|boot)/[\w./*+-]*[\w*+-])')
TEXT_EXT = ('.sh', '.py', '.lua', '.js', '.gdb')   # scripts; keys and expect files are data
MAX_DEPTH = 12


def parse_vars(make_p_text):
    """{name: value} from make -p's variable lines."""
    out = {}
    for line in make_p_text.splitlines():
        if line.startswith(('#', '\t', ' ')):
            continue
        m = VAR_LINE.match(line)
        if m:
            out[m.group(1)] = m.group(2)
    return out


def expand(text, variables, depth=0):
    """text with $(NAME) replaced by its value, as far as names are known."""
    if depth > MAX_DEPTH or '$' not in text:
        return text
    text = text.replace('$$', '\0')

    def one(m):
        v = variables.get(m.group(1))
        return m.group(0) if v is None else expand(v, variables, depth + 1)
    return VAR_REF.sub(one, text).replace('\0', '$$')


class Hasher:
    """Content hashes of files, remembered by size and date between runs."""

    def __init__(self):
        try:
            with open(CACHE) as f:
                self.cache = json.load(f)
        except (OSError, ValueError):
            self.cache = {}
        self.dirs, self.paths, self.scans = {}, {}, {}

    def save(self):
        os.makedirs(os.path.dirname(CACHE), exist_ok=True)
        with open(CACHE, 'w') as f:
            json.dump(self.cache, f)

    def file(self, path):
        try:
            st = os.stat(path)
        except OSError:
            return 'missing'
        if st.st_size > BIG_BYTES:
            return f'big:{st.st_size}:{st.st_mtime_ns}'
        got = self.cache.get(path)
        if got and got[0] == st.st_size and got[1] == st.st_mtime_ns:
            return got[2]
        h = hashlib.sha256()
        with open(path, 'rb') as f:
            for chunk in iter(lambda: f.read(1 << 20), b''):
                h.update(chunk)
        self.cache[path] = [st.st_size, st.st_mtime_ns, h.hexdigest()]
        return h.hexdigest()

    def tree(self, path, contents):
        """A directory's files: their contents, or (under build/) their sizes
        and dates; cached for the run."""
        key = (path, contents)
        if key not in self.dirs:
            h = hashlib.sha256()
            for d, subdirs, files in os.walk(path):
                subdirs.sort()
                for name in sorted(files):
                    p = os.path.join(d, name)
                    if contents:
                        h.update(f'{os.path.relpath(p, path)}:{self.file(p)}\n'.encode())
                    else:
                        try:
                            st = os.lstat(p)
                            h.update(f'{os.path.relpath(p, path)}:{st.st_size}:{st.st_mtime_ns}\n'.encode())
                        except OSError:
                            pass
            self.dirs[key] = h.hexdigest()
        return self.dirs[key]

    def path(self, rel):
        """rel's hash, worked out once a run: targets share most inputs."""
        if rel not in self.paths:
            self.paths[rel] = self._path(rel)
        return self.paths[rel]

    def _path(self, rel):
        p = os.path.join(ROOT, rel)
        in_build = rel.startswith('build/') or os.path.isabs(rel)
        if os.path.isdir(p):
            return ('dir:' if in_build else 'tree:') + self.tree(p, not in_build)
        return self.file(p)


def named_paths(text):
    """Repository paths a recipe or script names, globs expanded."""
    out = set()
    for tok in PATH_TOKEN.findall(text):
        tok = tok.rstrip('.')
        if '*' in tok:
            out.update(os.path.relpath(p, ROOT) for p in glob.glob(os.path.join(ROOT, tok)))
        elif os.path.exists(os.path.join(ROOT, tok)):
            out.add(tok)
    # the scheduler's own files decide what runs, not what a job does
    return {p for p in out if not (p.startswith('tests/') and p.count('/') == 1)}


def widen(rel):
    """tests/<dir>/x brings tests/<dir> (its scripts call each other);
    tests/smoke's keys, expect files and helpers stay single files."""
    parts = rel.split('/')
    if parts[0] == 'tests' and len(parts) > 2 and parts[1] != 'smoke':
        return '/'.join(parts[:2])
    return rel


def smoke_helpers():
    d = os.path.join(ROOT, 'tests', 'smoke')
    return sorted(os.path.relpath(os.path.join(d, n), ROOT) for n in os.listdir(d)
                  if os.path.isfile(os.path.join(d, n)))


def sub_makes(line, var_args):
    """The (variables, target) pairs a recipe line's $(MAKE) call names."""
    if '$(MAKE)' not in line:
        return []
    words = line.split('$(MAKE)', 1)[1].replace(';', ' ').split()
    sub_vars = tuple(sorted(set(var_args) | {w for w in words if '=' in w and not w.startswith('-')}))
    out = []
    for w in words:
        if w in ('&&', '||'):
            break
        if w == '\\' or w.startswith(('-', '$', '"', "'")) or '=' in w:
            continue
        out.append((sub_vars, w))
    return out


def walk(target, db, commit):
    """The expanded recipes reached from target, and the leaf files."""
    texts, leaves, seen, todo = [], set(), set(), [((), target)]
    while todo:
        var_args, t = todo.pop()
        if (var_args, t) in seen:
            continue
        seen.add((var_args, t))
        rules, recipes, _, variables = db(var_args)
        for line in recipes.get(t, []):
            text = expand(line, variables)
            texts.append(text.replace(commit, COMMIT_TOKEN) if commit else text)
            todo.extend(sub_makes(line, var_args))
        for d in rules.get(t, []):
            if d in rules:
                todo.append((var_args, d))
            elif d not in ('build', 'build/') and '=' not in d and not d.endswith(':'):
                leaves.add(d)
    return texts, leaves


def names_in(rel, hasher):
    """The paths rel names (a script, or a tests/ directory's scripts),
    worked out once a run."""
    if rel not in hasher.scans:
        p = os.path.join(ROOT, rel)
        files = [p] if os.path.isfile(p) else []
        if os.path.isdir(p) and rel.split('/')[0] == 'tests':
            files = [os.path.join(d, n) for d, _, ns in os.walk(p) for n in ns]
        got = set()
        for f in files:
            if f.endswith(TEXT_EXT) and os.path.getsize(f) < (1 << 20):
                with open(f, errors='replace') as fh:
                    got |= named_paths(fh.read())
        if not rel.startswith('tests/smoke'):
            # other tests' scripts mention keys and expect files in comments
            got = {g for g in got if not g.startswith(('tests/smoke/keys', 'tests/smoke/expect'))}
        skip = rel.startswith('tests/smoke') and os.path.isdir(p)
        hasher.scans[rel] = (skip, got)
    return hasher.scans[rel]


def scan_more(paths, hasher):
    """paths, with the files their scripts name, recursively; a smoke's keys
    and expect files count only when named, never as a directory."""
    out, todo = set(), list(paths)
    while todo:
        rel = widen(todo.pop())
        if rel in out:
            continue
        skip, got = names_in(rel, hasher)
        if not skip:
            out.add(rel)
            todo.extend(got - out)
    return out


def target_hash(target, db, hasher, commit):
    """(hash, listing) of target's inputs; listing says what went in."""
    texts, leaves = walk(target, db, commit)
    named = set()
    for t in texts:
        named |= named_paths(t)
    files = scan_more(named, hasher) | set(leaves) | set(smoke_helpers())
    lines = [f'recipe {hashlib.sha256(t.encode()).hexdigest()[:16]} {t[:160]}' for t in texts]
    lines += [f'file {p} {hasher.path(p)}' for p in sorted(files)]
    return hashlib.sha256('\n'.join(lines).encode()).hexdigest(), lines
