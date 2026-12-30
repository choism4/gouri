import os,glob,subprocess,sys,threading,json
for app in ('tauri','gouri'):
    print(app,flush=True)
    exe=glob.glob('parity-out/'+app+('/*.app/Contents/MacOS/*' if sys.platform=='darwin' else '/*.exe' if sys.platform=='win32' else '/parity-app'))[0]
    env=dict(os.environ,PARITY_WINDOWS='[]')
    if sys.platform=='darwin':env.update(DYLD_INSERT_LIBRARIES=os.path.abspath('popup.dylib'))
    p=subprocess.Popen([exe],env=env,stdout=subprocess.PIPE,stdin=subprocess.PIPE)
    timer=threading.Timer(55,p.kill)
    timer.start()
    try:
        for line in p.stdout:
            print(line.decode(errors='replace').strip(),flush=True)
            if b'"kind":"page"' in line:
                if sys.platform=='linux':subprocess.run(['wmctrl','-lp'])
                if sys.platform=='win32':
                    import ctypes as c
                    user=c.windll.user32
                    def enum(h,_):
                        pid=c.c_ulong()
                        user.GetWindowThreadProcessId(h,c.byref(pid))
                        if user.IsWindowVisible(h):
                            buf=c.create_unicode_buffer(128)
                            user.GetWindowTextW(h,buf,128)
                            if pid.value==p.pid or 'Edge' in buf.value: print(pid.value,h,buf.value,flush=True)
                        return True
                    user.EnumWindows(c.WINFUNCTYPE(c.c_bool,c.c_void_p,c.c_void_p)(enum),0)
                if b'"done"' in line:break
    finally:
        timer.cancel()
        p.kill()
        p.wait()
