import os,glob,subprocess,threading
exe=glob.glob('parity-out/tauri/*.app/Contents/MacOS/*')[0]
for case in range(7):
    print('Case',case,flush=True)
    env=dict(os.environ,PARITY_WINDOWS='[]',POPUP_CASE=str(case%6))
    if case!=6:env.update(DYLD_INSERT_LIBRARIES=os.path.abspath('popup.dylib'))
    p=subprocess.Popen([exe],env=env,stdout=subprocess.PIPE,stdin=subprocess.PIPE)
    timer=threading.Timer(20,p.kill)
    timer.start()
    try:
        for line in p.stdout:
            print(line.decode(errors='replace').strip(),flush=True)
            if b'"done"' in line:
                p.terminate()
                break
    finally:
        timer.cancel()
        print('exit',p.wait(timeout=10),flush=True)
