#!/usr/bin/env python3
"""scripts/board-sync.py (docs/06-guides/WORKFLOW.md, "The board"). Never put attribution in what it sends.
Mirror Burrow's plan (epics, features, waves, slices, bugs) onto GitHub: labels, milestones,
issues (closed when done), native sub-issues, and a private Projects v2 board.
Idempotent: every issue carries <!-- burrow-id: ID -->; state is rebuilt from GitHub on start and
kept in board-state.json beside this file. Dry run by default (writes nothing, only prints counts
and writes board-dryrun.json). Never puts tool/author attribution in anything it sends.
usage: board-sync.py --start ID | --done ID   (move a ticket's card; --done also closes the issue)
       board-sync.py [--apply] [--stage labels,milestones,project,issues,links,items] [--only PREFIX]
"""
import re, sys, os, json, glob, time, subprocess, datetime, collections, argparse
HERE = os.path.dirname(os.path.abspath(__file__)); ROOT = os.path.dirname(HERE); OUT = os.path.join(ROOT, 'build'); os.makedirs(OUT, exist_ok=True)
OWNER, REPO = 'decagondev', 'burrow'; BLOB = f'https://github.com/{OWNER}/{REPO}/blob/main/'
STATE = os.path.join(OUT, 'board-state.json'); LOG = os.path.join(OUT, 'board-sync.log')
BAD = re.compile(r'claude|anthropic|co-authored|generated with|sonnet|assistant|\bAI\b', re.I)
LABELS = {'epic': '5319e7', 'feature': '1d76db', 'slice': '0e8a16', 'bug': 'd73a4a', 'prior-work': 'bfd4f2',
          'wave-gate': 'fbca04', 'sev:blocker': 'b60205', 'sev:major': 'd93f0b', 'sev:minor': 'fef2c0',
          'sev:latent': 'c5def5', 'open-bug': 'e99695'}

def log(*a):
    s = ' '.join(str(x) for x in a); print(s, flush=True)
    with open(LOG, 'a', encoding='utf-8') as f: f.write(time.strftime('%F %T ') + s + '\n')
def clean(text, dropped):
    out = []
    for ln in text.splitlines():
        if BAD.search(ln): dropped.append(ln[:80]); continue
        out.append(ln)
    return '\n'.join(out)
def d(iso): return iso[:10]

# ---------------- parse ----------------
def parse():
    ep = collections.OrderedDict(); cur = None
    for i, ln in enumerate(open(f'{ROOT}/docs/04-plan/BACKLOG.md', encoding='utf-8').read().splitlines()):
        m = re.match(r'^## (E\d+) (.*)', ln)
        if m: cur = m.group(1); ep[cur] = dict(id=cur, title=m.group(2).strip(), exit='', why='', features=collections.OrderedDict(), line=i+1); continue
        if not cur: continue
        if ln.startswith('*Exit') and not ep[cur]['exit']: ep[cur]['exit'] = ln.strip()
        if ln.startswith('Why:') and not ep[cur]['why']: ep[cur]['why'] = ln[4:].strip()
        m = re.match(r'^\s*- (\[(.)\] )?(\*\*)?(E\d+\.F\d+)\b(.*)', ln)
        if m and m.group(4).startswith(cur + '.') and m.group(4) not in ep[cur]['features']:
            rest = re.sub(r'[*`]', '', m.group(5)).strip(' :')
            marks = re.findall(r'\[(.)\]', ln)
            ep[cur]['features'][m.group(4)] = dict(id=m.group(4), epic=cur, text=rest, marks=marks, line=i+1)
    waves = {}; slices = []
    for fn in sorted(glob.glob(f'{ROOT}/docs/04-plan/waves/WAVE-[0-9]*.md')):
        L = open(fn, encoding='utf-8').read().splitlines(); rel = os.path.relpath(fn, ROOT).replace('\\', '/')
        m = re.match(r'^# W(\d+) (.*?)\s+\(M(\d+)\)\s+—\s+status:\s*(\w+)', L[0]) or re.match(r'^# W(\d+) (.*?)\s+\(M(\d+)\)()', L[0])
        n = int(m.group(1)); goal = next((l[5:].strip() for l in L if l.startswith('Goal:')), '')
        waves[n] = dict(n=n, name=m.group(2).strip(), m=int(m.group(3)), status=m.group(4) or '', goal=goal, file=rel)
        heads = [i for i, l in enumerate(L) if re.match(r'^#{2,4} ', l)]
        for i, l in enumerate(L):
            h = re.match(r'^#{2,4} \[(.)\] (W(\d+)-S\d+) ?(.*)', l)
            if not h: continue
            nxt = next((j for j in heads if j > i), len(L)); body = '\n'.join(L[i+1:nxt]).strip()
            t = h.group(4); ref = re.search(r'\((E\d+[^)]*)\)\s*$', t)
            if ref: t = t[:ref.start()].strip()
            slices.append(dict(id=h.group(2), wave=int(h.group(3)), st=h.group(1), title=t, ref=ref.group(1) if ref else '', body=body, file=rel, line=i+1))
    bugs = []; B = open(f'{ROOT}/docs/living/BUGS_AND_MITIGATIONS.md', encoding='utf-8').read().splitlines()
    hs = [i for i, l in enumerate(B) if l.startswith('### BUG-')]
    for k, i in enumerate(hs):
        m = re.match(r'^### (BUG-\d{4})( \(open\))?:? ?(.*)', B[i]); blk = B[i+1:(hs[k+1] if k+1 < len(hs) else len(B))]
        title = m.group(3); isopen = bool(m.group(2)) or title.rstrip().endswith('(open)'); title = re.sub(r'\s*\(open\)$', '', title)
        def fld(name, n):
            for l in blk:
                mm = re.match(r'^- ' + name + r':\s*(.*)', l)
                if mm: return mm.group(1).strip()[:n]
            return ''
        found = fld('Found', 400)
        bugs.append(dict(id=m.group(1), title=title, open=isopen, found=found, sev=(fld('Severity', 60).split(' ')[0].strip('.,;:').lower()),
                         symptom=fld('Symptom', 450), cause=fld('Root cause', 550), reg=fld('Regression', 300), lesson=fld('Lesson', 250), line=i+1))
    cm = collections.defaultdict(list); wave_c = collections.defaultdict(list); first = None
    for l in subprocess.check_output(['git', '-C', ROOT, 'log', '--reverse', '--format=%H\t%cI\t%s%n%b%x00'], text=True, encoding='utf-8').split('\x00'):
        l = l.strip('\n')
        if not l: continue
        h, dt, rest = l.split('\t', 2); subj = rest.splitlines()[0]; first = first or d(dt)
        m = re.match(r'^(W\d+-S\d+)\b', subj)
        if m: cm[m.group(1)].append((h, d(dt)))
        m = re.match(r'^BUG-\d{4}\b', subj)
        for b in set(re.findall(r'BUG-\d{4}', rest)): cm['bug:' + b].append((h, d(dt)))
        m = re.match(r'^W(\d+):', subj)
        if m: wave_c[int(m.group(1))].append(d(dt))
    return ep, waves, slices, bugs, cm, wave_c, first

def build(ep, waves, slices, bugs, cm, wave_c, first):
    dropped = []; items = collections.OrderedDict(); sdate = {}
    wdate = {}
    for n in sorted(waves):
        ds = [cm[s['id']][-1][1] for s in slices if s['wave'] == n and s['id'] in cm]
        wdate[n] = max(ds) if ds else (max(wave_c[n]) if wave_c.get(n) else (wdate.get(n-1) or first))
    for s in slices:
        sdate[s['id']] = cm[s['id']][-1][1] if s['id'] in cm else wdate[s['wave']]
    kids = collections.defaultdict(list)
    for s in slices:
        r = re.match(r'(E\d+)(\.F\d+)?', s['ref']); s['parent'] = None
        if r:
            f = r.group(1) + (r.group(2) or '')
            if r.group(2) and f in ep.get(r.group(1), {}).get('features', {}): s['parent'] = f
            elif r.group(1) in ep: s['parent'] = r.group(1)
        if s['parent']: kids[s['parent']].append(s)
    def done_feature(f):
        ch = kids.get(f['id'], [])
        if any(c['st'] != 'x' for c in ch): return False
        if f['marks']: return all(x == 'x' for x in f['marks'])
        return bool(ch)
    rel = lambda t: ('\n\n' + clean(t, dropped)) if t else ''
    for e in ep.values():
        fs = list(e['features'].values()); direct = kids.get(e['id'], [])
        fdone = [done_feature(f) for f in fs]
        e['done'] = bool(fs or direct) and all(fdone) and all(c['st'] == 'x' for c in direct)
        e['dates'] = [sdate[c['id']] for c in direct]
        for f in fs: e['dates'] += [sdate[c['id']] for c in kids.get(f['id'], [])]
        body = f"{e['exit']}{rel('Why: ' + e['why'] if e['why'] else '')}\n\nFeatures: " + (', '.join(f['id'] for f in fs) or 'none listed') + f"\n\n[BACKLOG.md]({BLOB}docs/04-plan/BACKLOG.md#L{e['line']})"
        items[e['id']] = dict(id=e['id'], kind='epic', title=f"[{e['id']}] {e['title']}", body=clean(body, dropped), labels=['epic'], closed=e['done'], milestone=None, parent=None, date=max(e['dates']) if e['dates'] else None, status='Done' if e['done'] else 'Todo')
        for f in fs:
            f['done'] = done_feature(f); dts = [sdate[c['id']] for c in kids.get(f['id'], [])]
            text = f['text'] if f['text'] else e['title']
            ft = re.sub(r'\s+', ' ', re.sub(r'^(As an? [^,]*, I want )', '', text)); ft = ft[:110].rsplit(' ', 1)[0] if len(ft) > 110 else ft
            items[f['id']] = dict(id=f['id'], kind='feature', title=f"[{f['id']}] {ft}", body=clean(f"{text}\n\nEpic: {e['id']} {e['title']}\n\n[BACKLOG.md]({BLOB}docs/04-plan/BACKLOG.md#L{f['line']})", dropped),
                                  labels=['feature'], closed=f['done'], milestone=None, parent=e['id'], date=max(dts) if dts else None, status='Done' if f['done'] else 'Todo')
    for s in slices:
        w = waves[s['wave']]; gate = bool(re.match(r'^M\d+\b', s['title']))
        c = cm.get(s['id'], []); commits = '\n'.join(f'- {h}' for h, _ in c) if c else 'no commit recorded'
        body = (f"{clean(s['body'], dropped)[:2800]}\n\n---\nWave: W{w['n']} {w['name']} (M{w['m']})" + (f" · Epic/feature: {s['ref']}" if s['ref'] else '') +
                (f"\nDone: {sdate[s['id']]}" if s['st'] == 'x' else '') + f"\n\nCommits:\n{commits}\n\n[wave file]({BLOB}{s['file']}#L{s['line']})")
        items[s['id']] = dict(id=s['id'], kind='slice', title=f"{s['id']} {s['title']}"[:250], body=body, labels=['slice'] + (['prior-work'] if s['st'] == 'x' else []) + (['wave-gate'] if gate else []),
                              closed=s['st'] == 'x', milestone=s['wave'], parent=s['parent'], date=sdate[s['id']] if s['st'] == 'x' else None,
                              status={'x': 'Done', '~': 'In progress'}.get(s['st'], 'Todo'))
    for b in bugs:
        c = cm.get('bug:' + b['id'], []); fd = re.search(r'20\d\d-\d\d-\d\d', b['found']); mw = re.search(r'\bW(\d+)', b['found'])
        date = fd.group(0) if fd else (c[0][1] if c else None); wv = int(mw.group(1)) if mw and int(mw.group(1)) in waves else None
        parts = [f"**Found:** {b['found'][:300]}" if b['found'] else '', f"**Severity:** {b['sev']}" if b['sev'] else '', f"**Symptom:** {b['symptom']}" if b['symptom'] else '',
                 f"**Root cause:** {b['cause']}" if b['cause'] else '', f"**Regression:** {b['reg']}" if b['reg'] else '', f"**Lesson:** {b['lesson']}" if b['lesson'] else '',
                 'Commits:\n' + '\n'.join(f'- {h}' for h, _ in c[:12]) if c else 'Commits: no commit recorded', f"[Full entry]({BLOB}docs/living/BUGS_AND_MITIGATIONS.md#L{b['line']})"]
        lab = ['bug'] + ([f"sev:{b['sev']}"] if b['sev'] in ('blocker', 'major', 'minor', 'latent') else []) + (['open-bug'] if b['open'] else [])
        items[b['id']] = dict(id=b['id'], kind='bug', title=f"{b['id']} {b['title']}"[:250], body=clean('\n\n'.join(p for p in parts if p), dropped), labels=lab,
                              closed=not b['open'], milestone=wv, parent=None, date=None if b['open'] else (date or (c[-1][1] if c else None)), status='Todo' if b['open'] else 'Done')
    return items, dropped, wdate

# ---------------- github ----------------
def gh(args, payload=None, tries=12):
    wait = 90
    for t in range(tries):
        p = subprocess.run(['gh', 'api'] + args + (['--input', '-'] if payload is not None else []), input=json.dumps(payload) if payload is not None else None, capture_output=True, text=True, encoding='utf-8')
        out = (p.stdout or '') + (p.stderr or '')
        if p.returncode == 0:
            try: return json.loads(p.stdout) if p.stdout.strip() else {}
            except ValueError: return {'_raw': p.stdout}
        if re.search(r'rate limit|secondary|abuse|\b403\b|\b429\b|\b50[234]\b|timeout|temporar', out, re.I):
            log(f'  throttled/transient ({out.strip()[:120]!r}); sleeping {wait}s'); time.sleep(wait); wait = min(wait * 2, 900); continue
        raise RuntimeError(out.strip()[:600])
    raise RuntimeError('gave up: ' + out[:300])
def gql(q, v=None):
    r = gh(['graphql'], {'query': q, 'variables': v or {}})
    if r.get('errors'): raise RuntimeError(json.dumps(r['errors'])[:600])
    return r['data']
def load_state():
    return json.load(open(STATE)) if os.path.exists(STATE) else {'issues': {}, 'milestones': {}, 'project': {}, 'linked': [], 'items': {}}
def save_state(s): json.dump(s, open(STATE, 'w'), indent=1)
def raw_pages(text):
    dec = json.JSONDecoder(); i = 0; out = []
    while i < len(text):
        while i < len(text) and text[i].isspace(): i += 1
        if i >= len(text): break
        o, i = dec.raw_decode(text, i); out += o
    return out
def pause(): time.sleep(1.6)

def stage_labels(a):
    for n, c in LABELS.items():
        try: gh([f'repos/{OWNER}/{REPO}/labels', '-X', 'POST'], {'name': n, 'color': c}); log('label', n)
        except RuntimeError as e: log('label', n, 'exists/skip', str(e)[:60])
def stage_milestones(a, st, waves, wdate, items):
    ex = {m['title']: m for m in raw_pages(subprocess.run(['gh', 'api', '--paginate', f'repos/{OWNER}/{REPO}/milestones?state=all&per_page=100'], capture_output=True, text=True, encoding='utf-8').stdout or '[]')}
    for n, w in sorted(waves.items()):
        title = f"W{n} · {w['name']}"; st['milestones'][str(n)] = None
        if title in ex: st['milestones'][str(n)] = ex[title]['number']; continue
        done = w['status'].lower().startswith('done')
        r = gh([f'repos/{OWNER}/{REPO}/milestones', '-X', 'POST'], {'title': title, 'state': 'closed' if done else 'open', 'description': clean(f"M{w['m']}. {w['goal']}", [])[:500], 'due_on': wdate[n] + 'T12:00:00Z'})
        st['milestones'][str(n)] = r['number']; log('milestone', title, r['number']); save_state(st); pause()
def stage_project(a, st):
    P = st['project']
    if not P.get('id'):
        found = [p for p in json.loads(subprocess.run(['gh', 'project', 'list', '--owner', OWNER, '--limit', '100', '--format', 'json'], capture_output=True, text=True, encoding='utf-8').stdout)['projects'] if p['title'] == 'Burrow']
        if found: P.update(id=found[0]['id'], number=found[0]['number'])
        else:
            oid = gh([f'users/{OWNER}'])['node_id']; rid = gh([f'repos/{OWNER}/{REPO}'])['node_id']
            r = gql('mutation($o:ID!,$t:String!){createProjectV2(input:{ownerId:$o,title:$t}){projectV2{id number}}}', {'o': oid, 't': 'Burrow'})['createProjectV2']['projectV2']
            P.update(id=r['id'], number=r['number']); gql('mutation($p:ID!,$r:ID!){linkProjectV2ToRepository(input:{projectId:$p,repositoryId:$r}){repository{id}}}', {'p': P['id'], 'r': rid})
        save_state(st); log('project', P)
    gql('mutation($p:ID!,$r:String!){updateProjectV2(input:{projectId:$p,public:false,shortDescription:"Burrow: epics, features, slices and bugs",readme:$r}){projectV2{id}}}', {'p': P['id'], 'r': README})
    def fields():
        n = gql('query($p:ID!){node(id:$p){... on ProjectV2{fields(first:40){nodes{... on ProjectV2FieldCommon{id name} ... on ProjectV2SingleSelectField{options{id name}}}}}}}', {'p': P['id']})['node']['fields']['nodes']
        return {x['name']: x for x in n if x.get('name')}
    F = fields()
    want = ['Todo', 'Blocked', 'In progress', 'In review', 'Done']
    if [o['name'] for o in F['Status']['options']] != want:
        cols = ['GRAY', 'RED', 'BLUE', 'YELLOW', 'GREEN']
        gql('mutation($f:ID!,$o:[ProjectV2SingleSelectFieldOptionInput!]!){updateProjectV2Field(input:{fieldId:$f,singleSelectOptions:$o}){projectV2Field{... on ProjectV2SingleSelectField{id}}}}',
            {'f': F['Status']['id'], 'o': [{'name': n, 'color': c, 'description': ''} for n, c in zip(want, cols)]}); log('status options set')
    if 'Completed' not in F:
        gql('mutation($p:ID!){createProjectV2Field(input:{projectId:$p,dataType:DATE,name:"Completed"}){projectV2Field{... on ProjectV2Field{id}}}}', {'p': P['id']}); log('Completed field made')
    F = fields(); P['status_field'] = F['Status']['id']; P['completed_field'] = F['Completed']['id']
    P['options'] = {o['name']: o['id'] for o in F['Status']['options']}; save_state(st)
def stage_issues(a, st, items, only):
    pages = subprocess.run(['gh', 'api', '--paginate', f'repos/{OWNER}/{REPO}/issues?state=all&per_page=100'], capture_output=True, text=True, encoding='utf-8').stdout
    for i in raw_pages(pages) if pages.strip() else []:
        m = re.search(r'<!-- burrow-id: (\S+) -->', i.get('body') or '')
        if m: st['issues'].setdefault(m.group(1), {}).update(number=i['number'], node=i['node_id'], db=i['id'], closed=i['state'] == 'closed')
    save_state(st); n = 0
    for it in items.values():
        if only and not it['id'].startswith(only): continue
        rec = st['issues'].get(it['id'])
        if rec and rec.get('number'):
            if it['closed'] and not rec.get('closed'):
                gh([f"repos/{OWNER}/{REPO}/issues/{rec['number']}", '-X', 'PATCH'], {'state': 'closed', 'state_reason': 'completed'}); rec['closed'] = True; save_state(st); pause()
            continue
        pl = {'title': it['title'], 'body': it['body'] + f"\n\n<!-- burrow-id: {it['id']} -->", 'labels': it['labels']}
        if it['milestone'] is not None and st['milestones'].get(str(it['milestone'])): pl['milestone'] = st['milestones'][str(it['milestone'])]
        r = gh([f'repos/{OWNER}/{REPO}/issues', '-X', 'POST'], pl)
        rec = st['issues'][it['id']] = dict(number=r['number'], node=r['node_id'], db=r['id'], closed=False); save_state(st); pause()
        if it['closed']:
            gh([f"repos/{OWNER}/{REPO}/issues/{r['number']}", '-X', 'PATCH'], {'state': 'closed', 'state_reason': 'completed'}); rec['closed'] = True; save_state(st); pause()
        n += 1
        if n % 25 == 0: log(f'issues created this run: {n} (last {it["id"]} #{r["number"]})')
    log('issues stage done, created', n)
def stage_links(a, st, items, only):
    for it in items.values():
        if not it['parent'] or (only and not it['id'].startswith(only)): continue
        if it['id'] in st['linked']: continue
        c, p = st['issues'].get(it['id']), st['issues'].get(it['parent'])
        if not (c and p): continue
        try: gh([f"repos/{OWNER}/{REPO}/issues/{p['number']}/sub_issues", '-X', 'POST'], {'sub_issue_id': c['db']})
        except RuntimeError as e:
            if '422' not in str(e) and 'already' not in str(e).lower(): raise
        st['linked'].append(it['id']); save_state(st); pause()
def stage_items(a, st, items, only):
    P = st['project']
    for it in items.values():
        if only and not it['id'].startswith(only): continue
        rec = st['issues'].get(it['id'])
        if not rec or st['items'].get(it['id'], {}).get('done'): continue
        try: r = gql('mutation($p:ID!,$c:ID!){addProjectV2ItemById(input:{projectId:$p,contentId:$c}){item{id}}}', {'p': P['id'], 'c': rec['node']})['addProjectV2ItemById']['item']['id']
        except RuntimeError as e:
            if 'already exists' not in str(e): raise
            nodes = gql('query($c:ID!){node(id:$c){... on Issue{projectItems(first:20){nodes{id project{id}}}}}}', {'c': rec['node']})['node']['projectItems']['nodes']
            r = next(n['id'] for n in nodes if n['project']['id'] == P['id'])
        q = 'mutation($p:ID!,$i:ID!,$sf:ID!,$so:String!' + (',$cf:ID!,$cd:Date!' if it['date'] else '') + '){s:updateProjectV2ItemFieldValue(input:{projectId:$p,itemId:$i,fieldId:$sf,value:{singleSelectOptionId:$so}}){projectV2Item{id}}'
        v = {'p': P['id'], 'i': r, 'sf': P['status_field'], 'so': P['options'][it['status']]}
        if it['date']: q += 'c:updateProjectV2ItemFieldValue(input:{projectId:$p,itemId:$i,fieldId:$cf,value:{date:$cd}}){projectV2Item{id}}'; v.update(cf=P['completed_field'], cd=it['date'])
        gql(q + '}', v); st['items'][it['id']] = {'item': r, 'done': True}; save_state(st)
        if len(st['items']) % 50 == 0: log('project items', len(st['items']))
        time.sleep(0.4)

README = ("Burrow's plan as a board. Epics (E..) own features (E..F..), which own slices (Wnn-Snn); bugs (BUG-nnnn) stand alone. Waves are milestones.\n\n"
 "Work a ticket: pick a Todo ticket, assign yourself, move it to In progress, branch `<issue number>-<name>`, commit `Wnn-Snn: ...` (bugs `BUG-nnnn: ...`) with the test first, "
 "open a PR with a standalone `Closes #<number>` line, move to In review, merge, check Done. Blocked means a named dependency. Update the wave file and DEVLOG as in docs/06-guides/WORKFLOW.md. "
 "Commit messages, PRs, issues and comments describe only the change: no tool, author or assistant attribution of any kind.")

def move(a):
    st = load_state(); P = st['project']; tid = a.start or a.done; rec = st['issues'].get(tid)
    if not rec or tid not in st['items']: sys.exit(f'{tid}: not on the board; run board-sync.py --apply first')
    if a.done:
        gh([f"repos/{OWNER}/{REPO}/issues/{rec['number']}", '-X', 'PATCH'], {'state': 'closed', 'state_reason': 'completed'})
    q = 'mutation($p:ID!,$i:ID!,$sf:ID!,$so:String!){updateProjectV2ItemFieldValue(input:{projectId:$p,itemId:$i,fieldId:$sf,value:{singleSelectOptionId:$so}}){projectV2Item{id}}}'
    gql(q, {'p': P['id'], 'i': st['items'][tid]['item'], 'sf': P['status_field'], 'so': P['options']['Done' if a.done else 'In progress']})
    if a.done:
        c = P['completed_field']; gql('mutation($p:ID!,$i:ID!,$f:ID!,$d:Date!){updateProjectV2ItemFieldValue(input:{projectId:$p,itemId:$i,fieldId:$f,value:{date:$d}}){projectV2Item{id}}}', {'p': P['id'], 'i': st['items'][tid]['item'], 'f': c, 'd': time.strftime('%Y-%m-%d')})
    print(tid, '-> Done' if a.done else '-> In progress', f"(issue #{rec['number']})")

def main():
    ap = argparse.ArgumentParser(); ap.add_argument('--apply', action='store_true'); ap.add_argument('--stage', default='labels,milestones,project,issues,links,items'); ap.add_argument('--only', default=''); ap.add_argument('--start', default=''); ap.add_argument('--done', default='')
    a = ap.parse_args(); stages = a.stage.split(',')
    if a.start and a.done: ap.error('--start and --done are one move each: run it twice')
    if a.start or a.done: return move(a)
    ep, waves, slices, bugs, cm, wave_c, first = parse(); items, dropped, wdate = build(ep, waves, slices, bugs, cm, wave_c, first)
    cnt = collections.Counter(i['kind'] for i in items.values()); closed = sum(i['closed'] for i in items.values())
    log('items', dict(cnt), 'total', len(items), 'closed', closed, 'open', len(items) - closed, 'milestones', len(waves), 'lines dropped by attribution filter', len(dropped))
    ch = collections.Counter(i['parent'] for i in items.values() if i['parent'])
    log('parents over 100 children:', [k for k, v in ch.items() if v > 100], '| slices without parent:', sum(1 for i in items.values() if i['kind'] == 'slice' and not i['parent']),
        '| no milestone:', sum(1 for i in items.values() if i['kind'] in ('slice', 'bug') and i['milestone'] is None), '| no date but closed:', sum(1 for i in items.values() if i['closed'] and not i['date'] and i['kind'] in ('slice', 'bug')))
    bad = [i['id'] for i in items.values() if BAD.search(i['title'] + i['body'])]; assert not bad, bad
    if not a.apply:
        json.dump(dict(items=list(items.values()), dropped=dropped), open(os.path.join(OUT, 'board-dryrun.json'), 'w'), indent=1); log('dry run: wrote board-dryrun.json; nothing sent'); return
    st = load_state()
    if 'labels' in stages: stage_labels(a)
    if 'milestones' in stages: stage_milestones(a, st, waves, wdate, items)
    if 'project' in stages: stage_project(a, st)
    if 'issues' in stages: stage_issues(a, st, items, a.only)
    if 'links' in stages: stage_links(a, st, items, a.only)
    if 'items' in stages: stage_items(a, st, items, a.only)
    log('done')
main()
