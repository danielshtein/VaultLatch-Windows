"""Use PowerShell Core on a non-Windows host with no disk or BitLocker modules."""
from pathlib import Path
import os,subprocess
import sys
if sys.platform == 'win32':
    raise SystemExit('This simulation only runs outside Windows.')
path=Path(__file__).with_name('mock-volume.ps1')
volume = '\\\\?\\Volume{00001111-2222-3333-4444-555566667777}\\'
cases = [
    ('open','ok',0),('new','ok',0),('retry','ok',0),('close','ok',0),
    ('open','wrong',23),('new','policy',24),('open','stillLocked',1),('open','auto',1),
    ('open','cipher',1),('new','boot',1),('open','duplicate',1),('open','letter',1),
    ('open','missing',1),('close','busy',1),('close','different',1)]
for op,sc,expected in cases:
    env=dict(os.environ,VL_DISK_OP=op,VL_DISK_FILE='test',VL_DISK_NUMBER='91',
             VL_EXPECTED_VOLUME=volume if sc!='different' else 'other',SCENARIO=sc)
    r=subprocess.run(['pwsh','-NoProfile','-NonInteractive','-File',str(path)],
        env=env,input='mock-key'.encode('utf-16le'),capture_output=True,timeout=15)
    print(op,sc,r.returncode,flush=True)
    assert r.returncode==expected,(op,sc,r.stderr)
    assert r.stdout.decode()==(volume if expected==0 and op!='close' else ''),r.stdout
    assert b'mock-key' not in r.stderr
