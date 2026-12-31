#!/usr/bin/env python3
"""parallel.py - run make test's smoke targets side by side (E32.F01).

Usage: tests/parallel.py [--cpus 4,1] [--jobs N] [--vcpus N] [--only t1,t2] [--full]

Every top-level target of `make test` after the quick serial ones is a job,
run once per CPU count as `make <target> SMP=<n> OUT=build/par/<n>/<target>
PORT_BASE=<p>` with its output in that folder's make.log. Jobs start longest
first (build/par/times.json from the last run, else the timeout sums) while
the guest CPUs of the running jobs stay within --vcpus. A job that runs past
three times its expected time is stopped and reported as a hang. A job whose
inputs (tests/parskip.py) are what they were at its last pass is skipped and
named, unless --full (every wave's end and checkpoints: make test-par FULL=1)
or --only.

What it must never do: retry a failed job (a smoke that fails only under load
has a wait that depends on speed, a bug to fix), or run two jobs with the same
folder or port block. Design: docs/05-testing/PARALLEL_SUITE.md.
"""
import argparse
import json
import os
import signal
import subprocess
import sys
import time

import parskip

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PAR = os.path.join(ROOT, 'build', 'par')
TIMES = os.path.join(PAR, 'times.json')
SERIAL = ['test-unit', 'census', 'fat-interop', 'ext2-interop', 'ext4-interop', 'exfat-interop', 'ntfs-interop', 'uefi-interop']
PASSES = os.path.join(PAR, 'passes.json')
PORT_FIRST, PORT_BLOCK = 20000, 100
# Seconds when no run was timed yet: the sums of each target's smoke timeouts
# (a survey of 2026-11-22), which overestimate, so the order is still right.
GUESS_S = {
    'gcc-smoke': 2700, 'gcc-demo-smoke': 2400, 'python-smoke': 1800, 'gcc-pyext-smoke': 1800,
    'python-demo-smoke': 1500, 'usb-smoke': 1380, 'uefi-smoke': 1140, 'usb-desktop-smoke': 1140,
    'virtio-smoke': 1110, 'storage-smoke': 1080, 'reboot-smoke': 780, 'uefi-ktest': 630,
    'java-demo-smoke': 1800, 'java-swing-smoke': 600,  # W45-S08, S09: their smoke timeouts
    'man-smoke': 400,  # W58-S01: the same
    'man-demo-smoke': 400,
    'bash-smoke': 400,  # W46-S01: its smoke's timeout
    'bash-tests': 600,  # W46-S02: the host's run, then ~3 min on Burrow
    'gnu-smoke': 300,  # W46-S03
    'dotnet-smoke': 1200,  # W48-S02: the host's run of check.sh, then ~6 min on Burrow
    'dotnet-net-smoke': 600,  # W48-S06: two builds and the checks, ~6 min on one CPU
    'pwsh-smoke': 900,  # W48-S07: the host's run, then pwsh on the console and in st
    'avalonia-smoke': 700,  # W48-S09: a build from the feed, then the window in dwm
    'alpine-programs-smoke': 1350,  # W53-S08: six boots, ~22 min on one CPU
    'ext4-root-smoke': 1500,  # W57-S07: unix, dev, gcc and pod smokes on ext4
    'dotnet-demo-smoke': 1200,  # W48-S10: tests, a build, the server, PowerShell and the view
}
GUESS_DEFAULT_S = 300
# Targets that boot on 1 and 4 CPUs themselves (or always 4): run once.
# bash-tests always boots 4 (W46-S02): on one CPU trap3.sub's pipeline
# interleaves its xtrace writes and ifs-posix runs past its time limit.
# A video call is too much for one CPU (W60-S08, S10): 3 pictures a second
# each way, and no time left for the dialogs that are clicked.
ONCE = {'ktest', 'uefi-ktest', 'acpi-smoke', 'bash-tests', 'video-call-smoke', 'calls-demo-smoke'}
# Targets whose host halves use fixed names (ports-smoke runs socknames on
# the host with /tmp/socknames.sock): never two of them at once.
ALONE = {'ports-smoke'}


def test_targets():
    """The prerequisites of the Makefile's test: rule, in its order."""
    with open(os.path.join(ROOT, 'Makefile')) as f:
        for line in f:
            if line.startswith('test:'):
                return line.split(':', 1)[1].split()
    raise SystemExit('parallel: no test: rule in the Makefile')


DBS = {}


def make_db(var_args):
    """make -pq's rules: {target: prerequisites}, each target's recipe lines
    (to follow the $(MAKE) calls inside them), the phony set and the
    variables; one make run per set of variables."""
    if var_args not in DBS:
        DBS[var_args] = read_db(var_args)
    return DBS[var_args]


def read_db(var_args):
    out = subprocess.run(['make', '-pq', *var_args, '.burrow-no-such-goal'], cwd=ROOT,
                         capture_output=True, text=True, errors='replace').stdout
    rules, recipes, phony, cur, skip = {}, {}, set(), None, False
    for line in out.splitlines():
        if line == '# Not a target:':
            skip = True
            continue
        if line.startswith('\t') and cur:
            recipes[cur].append(line)
            continue
        m = not line.startswith(('#', ' ', '\t')) and ':' in line and '=' not in line.split(':', 1)[0]
        if not m:
            if not line.strip():
                cur = None
            continue
        name, deps = line.split(':', 1)
        if deps.startswith(('=', ':')):
            continue
        cur = None
        if skip:
            skip = False
            continue
        deps = deps.replace('|', ' ').split()
        if name == '.PHONY':
            phony.update(deps)
            continue
        for n in name.split():
            rules.setdefault(n, []).extend(deps)
            recipes.setdefault(n, [])
            cur = n
    return rules, recipes, phony, parskip.parse_vars(out)


def prereq_files(targets):
    """Every file the targets need, reached through prerequisites and the
    $(MAKE) calls in recipes, grouped by the variables those calls set:
    [(var_args, [files])]. Built once before the jobs fan out, so no two
    jobs build the same file."""
    groups, todo, seen = {}, [((), t) for t in targets], set()
    while todo:
        var_args, t = todo.pop()
        if (var_args, t) in seen:
            continue
        seen.add((var_args, t))
        rules, recipes, phony, _ = make_db(var_args)
        if t not in phony and (t in rules or t.startswith("build/")):   # build/x-expect/: pattern rules
            groups.setdefault(var_args, set()).add(t)
        for d in rules.get(t, []):
            todo.append((var_args, d))
        for line in recipes.get(t, []):
            todo.extend(parskip.sub_makes(line, var_args))
    return [(v, sorted(fs)) for v, fs in groups.items()]


def build_prereqs(targets, env_extra):
    env = dict(os.environ, **env_extra)
    ok = True
    for var_args, files in prereq_files(targets):
        print(f'prerequisites {" ".join(var_args) or "(default)"}: {len(files)} files', flush=True)
        r = subprocess.run(['make', '-k', *var_args, *files], cwd=ROOT, env=env,
                           stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True)
        if r.returncode != 0:
            ok = False
            print(r.stderr[-2000:], flush=True)
    return ok


def load_json(path):
    try:
        with open(path) as f:
            return json.load(f)
    except (OSError, ValueError):
        return {}


def load_times():
    return load_json(TIMES)


def head_commit():
    """HEAD's short name, with + when the tree has changes not committed."""
    def git(*a):
        return subprocess.run(['git', *a], cwd=ROOT, capture_output=True, text=True).stdout.strip()
    return git('rev-parse', '--short', 'HEAD') + ('+' if git('status', '--porcelain', '-uno') else '')


def job_hashes(jobs, env_extra):
    """{job key: hash of its target's inputs and the machine it boots on};
    each target's listing in build/par/inputs/<target>.txt."""
    hasher, by_target = parskip.Hasher(), {}
    commit = make_db(())[3].get('KERNEL_COMMIT', '')
    qemu = subprocess.run(['qemu-system-x86_64', '--version'], capture_output=True, text=True).stdout
    os.makedirs(os.path.join(PAR, 'inputs'), exist_ok=True)
    for t in sorted({j.target for j in jobs}):
        by_target[t], lines = parskip.target_hash(t, make_db, hasher, commit)
        with open(os.path.join(PAR, 'inputs', t + '.txt'), 'w') as f:
            f.write('\n'.join(lines) + '\n')
    hasher.save()
    env = f'{env_extra.get("ACCEL", "")} {env_extra.get("QEMU_CPU", "")} {qemu.splitlines()[:1]}'
    return {j.key: parskip.hashlib.sha256(f'{by_target[j.target]} {j.cpus} {env}'.encode()).hexdigest()
            for j in jobs}


def expected_s(times, key, target):
    return times.get(key) or GUESS_S.get(target, GUESS_DEFAULT_S)


class Job:
    def __init__(self, target, cpus, times):
        self.target, self.cpus = target, cpus
        self.key = f'{cpus}/{target}'
        self.out = os.path.join(PAR, str(cpus), target)
        self.expect_s = expected_s(times, self.key, target)
        self.vcpus = 4 if target in ONCE else cpus
        self.proc = self.start_t = self.end_t = self.slot = None
        self.status = None

    def start(self, slot, env_extra):
        os.makedirs(self.out, exist_ok=True)
        self.slot, self.start_t = slot, time.time()
        env = dict(os.environ, SMP=str(self.cpus), OUT=os.path.relpath(self.out, ROOT),
                   PORT_BASE=str(PORT_FIRST + slot * PORT_BLOCK), **env_extra)
        log = open(os.path.join(self.out, 'make.log'), 'w')
        self.proc = subprocess.Popen(['make', self.target], cwd=ROOT, env=env, stdout=log,
                                     stderr=subprocess.STDOUT, start_new_session=True)
        log.close()

    def poll(self):
        if self.proc.poll() is not None:
            self.status = 'PASS' if self.proc.returncode == 0 else 'FAIL'
            self.end_t = time.time()
            return True
        if time.time() - self.start_t > 3 * self.expect_s + 300:
            os.killpg(self.proc.pid, signal.SIGKILL)
            self.proc.wait()
            self.status = 'HANG'
            self.end_t = time.time()
            return True
        return False

    def minutes(self):
        # The job's own duration, fixed when poll saw it finish: main saves
        # these after the whole run, so time.time() there would be the suite's end.
        return ((self.end_t or time.time()) - self.start_t) / 60


def run(jobs, max_jobs, max_vcpus, env_extra):
    pending = sorted(jobs, key=lambda j: -j.expect_s)
    running, done, t0 = [], [], time.time()
    while pending or running:
        for j in [j for j in running if j.poll()]:
            running.remove(j)
            done.append(j)
            print(f'{j.status} {j.key} ({j.minutes():.1f} min) {os.path.relpath(j.out, ROOT)}/make.log', flush=True)
        busy = sum(j.vcpus for j in running)
        free_slots = sorted(set(range(max_jobs)) - {j.slot for j in running})
        for j in list(pending):
            if not free_slots:
                break
            if running and busy + j.vcpus > max_vcpus:
                continue   # a smaller job may still fit
            if j.target in ALONE and any(r.target == j.target for r in running):
                continue
            pending.remove(j)
            j.start(free_slots.pop(0), env_extra)
            running.append(j)
            busy += j.vcpus
        time.sleep(1)
    return done, time.time() - t0


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--cpus', default='4,1')
    ap.add_argument('--jobs', type=int, default=int(os.environ.get('PAR_JOBS', 4)))
    ap.add_argument('--vcpus', type=int, default=int(os.environ.get('PAR_VCPUS', 12)))
    ap.add_argument('--only', default='')
    ap.add_argument('--full', action='store_true', help='run every job, unchanged or not')
    ap.add_argument('--no-prereqs', action='store_true', help='skip building the prerequisites first')
    args = ap.parse_args()
    targets = [t for t in test_targets() if t not in SERIAL]
    if args.only:
        want = args.only.split(',')
        targets = [t for t in targets if t in want]
    times = load_times()
    cpus = [int(c) for c in args.cpus.split(',')]
    jobs = [Job(t, c, times) for i, c in enumerate(cpus) for t in targets if i == 0 or t not in ONCE]
    env_extra = {k: os.environ[k] for k in ('ACCEL', 'QEMU_CPU') if k in os.environ}
    t0 = time.time()
    if not args.no_prereqs and not build_prereqs(targets, env_extra):
        print('parallel: some prerequisites did not build; the jobs that need them will fail', flush=True)
    print(f'prerequisites took {(time.time() - t0) / 60:.1f} min; {len(jobs)} jobs', flush=True)
    passes = load_json(PASSES)
    hashes = job_hashes(jobs, env_extra)
    skipped = [] if args.full or args.only else [j for j in jobs if passes.get(j.key, {}).get('hash') == hashes[j.key]]
    for j in skipped:
        print(f'SKIP {j.key}: unchanged since {passes[j.key]["commit"]}', flush=True)
    done, _ = run([j for j in jobs if j not in skipped], args.jobs, args.vcpus, env_extra)
    wall_s = time.time() - t0
    commit = head_commit()
    for j in done:
        if j.status == 'PASS':
            times[j.key] = round(j.minutes() * 60)
            passes[j.key] = {'hash': hashes[j.key], 'commit': commit}
        else:
            passes.pop(j.key, None)
    os.makedirs(PAR, exist_ok=True)
    with open(TIMES, 'w') as f:
        json.dump(times, f, indent=1, sort_keys=True)
    with open(PASSES, 'w') as f:
        json.dump(passes, f, indent=1, sort_keys=True)
    bad = [j for j in done if j.status != 'PASS']
    print(f'{len(done)} jobs, {len(bad)} failed, {len(skipped)} skipped as unchanged, {wall_s / 60:.1f} min wall')
    for j in bad:
        print(f'  {j.status} {j.key}: {os.path.relpath(j.out, ROOT)}/make.log')
    sys.exit(1 if bad else 0)


if __name__ == '__main__':
    main()
