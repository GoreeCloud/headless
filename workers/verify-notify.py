# SPDX-License-Identifier: Apache-2.0
# Run only in a verified private network namespace with reviewed local binaries.
import pathlib,os,hashlib,json,secrets,subprocess,urllib.request,urllib.error,time,base64,sys,tempfile
assert os.readlink('/proc/self/ns/net')!=os.environ['PARENT_NET']
assert sorted(os.listdir('/sys/class/net'))==['lo']
os.umask(0o077)
assert len(sys.argv)==3, 'usage: verify-notify.py NOTIFYD HEADLESS'
notifyd,exe=[pathlib.Path(p).resolve(strict=True) for p in sys.argv[1:]]
assert all(p.is_file() and os.access(p,os.X_OK) for p in (notifyd,exe))
fixture=tempfile.TemporaryDirectory(prefix='headless-notify-qa-')
root=pathlib.Path(fixture.name)
state=root/'test-state';state.mkdir(mode=0o700)
data=root/'notify-data';data.mkdir(mode=0o700)
mon=state/'gc-headless-monitor';mon.mkdir(mode=0o700)
publisher=secrets.token_hex(32);subscriber=secrets.token_hex(32)
(root/'publisher-token').write_text(publisher)
(root/'subscriber-token').write_text(subscriber)
(root/'config.json').write_text(json.dumps({'credentials':[{'id':'test-publisher','sha256':hashlib.sha256(publisher.encode()).hexdigest(),'write':['test']},{'id':'test-subscriber','sha256':hashlib.sha256(subscriber.encode()).hexdigest(),'read':['test']}]}))
ids=['a'*32,'b'*32]
v={'version':1,'baseline':'reference','baselineSha256':'c'*64,'intervalSeconds':60,'maxChangedBps':0,'nextDue':'2026-12-08T12:00:00Z','episode':True,'history':[],'outbox':[{'id':ids[0],'event':'changed'},{'id':ids[1],'event':'recovered'}]}
raw=json.dumps(v,separators=(',',':')).encode()
(mon/'schedule-test.json').write_text(json.dumps({'sha256':hashlib.sha256(raw).hexdigest(),'payload':base64.b64encode(raw).decode()}))
os.environ['XDG_STATE_HOME']=str(state)
def cli(args,ok=True):
 p=subprocess.run([str(exe),'monitor','named','test',*args],capture_output=True,text=True,timeout=12)
 assert (p.returncode==0)==ok, 'unexpected Headless status '+str(p.returncode)
 return json.loads(p.stdout) if p.stdout else None
def request(method,path,token=None,body=None,key=None):
 h={}
 if token:h['Authorization']='Bearer '+token
 if key:h['Idempotency-Key']=key
 if body is not None:h['Content-Type']='application/json'
 req=urllib.request.Request('http://127.0.0.1:17871'+path,method=method,headers=h,data=json.dumps(body).encode() if body is not None else None)
 with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req,timeout=3) as r:return r.status,json.load(r)
p=subprocess.Popen([str(notifyd),'-config',str(root/'config.json'),'-data',str(data)],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
try:
 for _ in range(80):
  assert p.poll() is None,'Notify startup failed'
  try:
   if request('GET','/healthz')[0]==200:break
  except OSError:time.sleep(.1)
 else:raise RuntimeError('Notify readiness failed')
 key='headless-'+ids[0]
 # Simulate remote acceptance with missing local confirmation. The stable key must replay.
 message={'topic':'test','source':'headless','title':'Headless change detected','message':'An isolated fixture differs from its saved reference.','priority':3}
 status,receipt=request('POST','/api/v1/notifications',publisher,message,key)
 assert status==201 and receipt['cursor']==1
 cli(['publish',key,'test',str(root/'subscriber-token')],False)
 pending=cli(['outbox']);assert len(pending['pending'])==2 and pending['pending'][0]['topic']=='test'
 r=cli(['publish',key,'test',str(root/'publisher-token')]);assert r['cursor']==1
 cli(['publish',key,'test',str(root/'publisher-token')],False)
 r=cli(['publish','headless-'+ids[1],'test',str(root/'publisher-token')]);assert r['cursor']==2
 out=cli(['outbox']);assert out['pending']==[] and [a['cursor'] for a in out['accepted']]==[1,2]
 status,events=request('GET','/api/v1/topics/test/events',subscriber)
 assert status==200
 rows=events if isinstance(events,list) else events['events']
 assert len(rows)==2 and [r['cursor'] for r in rows]==[1,2]
 print('PASS: isolated actual Notify SQLite API, denied subscriber, remote replay cursor 1, fresh recovery cursor 2, exactly two stored events, durable retirement and no duplicate resend')
finally:
 p.terminate()
 assert p.wait(timeout=10)==0
 fixture.cleanup()
