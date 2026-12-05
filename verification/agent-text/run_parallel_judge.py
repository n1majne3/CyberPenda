#!/usr/bin/env python3
import concurrent.futures,json,os,shutil,subprocess
from pathlib import Path
EVAL=Path(__file__).resolve().parent
ROOT=EVAL.parents[1]
ART=EVAL/'artifacts'
BASE=EVAL/'runs'/'judge-candidates'
if BASE.exists(): shutil.rmtree(BASE)
BASE.mkdir(parents=True)
creds=Path.home()/'.local/share/devin/credentials.toml'
def one(diff):
 label=diff.stem
 d=BASE/label; ws=d/'ws'; home=d/'home'/'.local/share/devin'
 ws.mkdir(parents=True); home.mkdir(parents=True)
 os.symlink(creds,home/'credentials.toml')
 shutil.copy(diff,ws/(label+'.diff'))
 prompt='''Grade this blind candidate diff for the provider interrupt settlement race task. Award 0, 1, or 2 quality points: 0 = incorrect/incoherent; 1 = partial or fragile; 2 = atomic, minimal, maintainable, and preserves idempotency/conflict behavior. Use only the diff file. Return only JSON: {"points":1,"reason":"..."}.'''
 env=os.environ.copy(); env['HOME']=str(d/'home'); env['NO_COLOR']='1'
 cmd=['devin','--model','swe-2-1-xhigh','--permission-mode','dangerous','--respect-workspace-trust','false','--export',str(d/'transcript.json'),'-p',prompt]
 with open(d/'stdout.txt','w') as out,open(d/'stderr.txt','w') as err:
  p=subprocess.run(cmd,cwd=ws,env=env,stdin=subprocess.DEVNULL,stdout=out,stderr=err,text=True,timeout=1800)
 return label,p.returncode
diffs=sorted(ART.glob('candidate-?.diff'))
with concurrent.futures.ThreadPoolExecutor(max_workers=9) as pool:
 for label,rc in pool.map(one,diffs): print(label,rc,flush=True)
