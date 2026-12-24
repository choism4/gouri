// What becomes of the handlers of a toast when nobody holds the toast any more.

#[cfg(not(windows))]
fn main() {}

#[cfg(windows)]
fn main() -> windows::core::Result<()> {
    use std::sync::atomic::{AtomicUsize, Ordering::SeqCst};
    use std::{sync::Arc, thread::sleep, time::Duration};
    use tauri_winrt_notification::Toast;
    use windows::core::{h, IUnknown, Interface};
    use windows::Data::Xml::Dom::XmlDocument;
    use windows::Foundation::TypedEventHandler;
    use windows::UI::Notifications::*;

    #[derive(Clone, Default)]
    struct Count {
        dropped: Arc<AtomicUsize>,
        activated: Arc<AtomicUsize>,
        hidden: Arc<AtomicUsize>,
        other: Arc<AtomicUsize>,
    }
    struct Guard(Arc<AtomicUsize>);
    impl Drop for Guard {
        fn drop(&mut self) {
            self.0.fetch_add(1, SeqCst);
        }
    }
    impl Count {
        fn say(&self, when: &str) {
            println!(
                "{when}: {} handlers dropped, {} activated, {} hidden, {} other",
                self.dropped.load(SeqCst),
                self.activated.load(SeqCst),
                self.hidden.load(SeqCst),
                self.other.load(SeqCst)
            );
        }
    }
    fn refs<T: Interface>(o: &T) -> u32 {
        let raw = o.as_raw();
        unsafe {
            let vtable = *(raw as *mut *mut windows::core::IUnknown_Vtbl);
            ((*vtable).AddRef)(raw);
            ((*vtable).Release)(raw)
        }
    }
    let _: Option<IUnknown> = None;

    let document = || -> windows::core::Result<XmlDocument> {
        let d = XmlDocument::new()?;
        d.LoadXml(h!("<toast duration=\"short\"><visual><binding template=\"ToastGeneric\"><text id=\"1\">handlers</text></binding></visual><audio silent=\"true\"/></toast>"))?;
        Ok(d)
    };
    let attach = |toast: &ToastNotification, c: &Count| -> windows::core::Result<(i64, i64)> {
        let (guard, n) = (Guard(c.dropped.clone()), c.activated.clone());
        let a = toast.Activated(&TypedEventHandler::new(move |_, _| {
            let _ = &guard;
            n.fetch_add(1, SeqCst);
            Ok(())
        }))?;
        let (guard, hidden, other) = (Guard(c.dropped.clone()), c.hidden.clone(), c.other.clone());
        let d = toast.Dismissed(&TypedEventHandler::new(
            move |_, args: windows::core::Ref<ToastDismissedEventArgs>| {
                let _ = &guard;
                match args.as_ref().and_then(|a| a.Reason().ok()) {
                    Some(ToastDismissalReason::ApplicationHidden) => hidden.fetch_add(1, SeqCst),
                    _ => other.fetch_add(1, SeqCst),
                };
                Ok(())
            },
        ))?;
        Ok((a, d))
    };

    let c = Count::default();
    for i in 0..10 {
        let toast = ToastNotification::CreateToastNotification(&document()?)?;
        if i == 0 {
            println!("a toast without handlers has {} references", refs(&toast));
        }
        attach(&toast, &c)?;
        if i == 0 {
            println!("with handlers {}", refs(&toast));
        }
    }
    c.say("10 toasts that were never shown");

    let c = Count::default();
    for _ in 0..10 {
        let toast = ToastNotification::CreateToastNotification(&document()?)?;
        let (a, d) = attach(&toast, &c)?;
        toast.RemoveActivated(a)?;
        toast.RemoveDismissed(d)?;
    }
    c.say("10 toasts that were never shown, handlers removed");

    let notifier = ToastNotificationManager::CreateToastNotifierWithId(h!("{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\\WindowsPowerShell\\v1.0\\powershell.exe"))?;
    println!("setting {:?}", notifier.Setting());
    let c = Count::default();
    for i in 0..6 {
        let toast = ToastNotification::CreateToastNotification(&document()?)?;
        attach(&toast, &c)?;
        notifier.Show(&toast)?;
        if i % 2 == 1 {
            sleep(Duration::from_millis(500));
        }
        notifier.Hide(&toast)?;
        println!("shown and hidden: {} references", refs(&toast));
    }
    c.say("6 toasts just after Hide");
    sleep(Duration::from_secs(20));
    c.say("6 toasts 20 s after Hide");

    let c = Count::default();
    for _ in 0..4 {
        let (g1, n) = (Guard(c.dropped.clone()), c.activated.clone());
        let (g2, hidden, other) = (Guard(c.dropped.clone()), c.hidden.clone(), c.other.clone());
        Toast::new(Toast::POWERSHELL_APP_ID)
            .title("the crate itself")
            .duration(tauri_winrt_notification::Duration::Short)
            .sound(None)
            .on_activated(move |_| {
                let _ = &g1;
                n.fetch_add(1, SeqCst);
                Ok(())
            })
            .on_dismissed(move |reason| {
                let _ = &g2;
                match reason {
                    Some(ToastDismissalReason::ApplicationHidden) => hidden.fetch_add(1, SeqCst),
                    _ => other.fetch_add(1, SeqCst),
                };
                Ok(())
            })
            .show()
            .expect("show");
    }
    c.say("4 toasts of the crate just after show");
    sleep(Duration::from_secs(60));
    c.say("4 toasts of the crate 60 s later");
    Ok(())
}
