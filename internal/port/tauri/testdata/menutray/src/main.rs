// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Runs scenarios.txt with the published tauri crate and its mock runtime, and prints each line, the native
// calls that it makes (headless/*.rs) and the answer. menutray_test.go does the same with the Go translation.

use serde_json::Value;
use tauri::image::Image;
use tauri::ipc::{CallbackFn, InvokeBody, InvokeResponseBody};
use tauri::menu::{
    AboutMetadata, AboutMetadataBuilder, CheckMenuItem, CheckMenuItemBuilder, IconMenuItem, IconMenuItemBuilder, IsMenuItem, Menu,
    MenuBuilder, MenuItem, MenuItemBuilder, MenuItemKind, NativeIcon, PredefinedMenuItem, Submenu, SubmenuBuilder,
};
use tauri::test::{get_ipc_response, mock_builder, mock_context, noop_assets, MockRuntime, INVOKE_KEY};
use tauri::tray::{TrayIconBuilder, TrayIconEvent};
use tauri::webview::InvokeRequest;
use tauri::{App, Manager, WebviewWindow, WebviewWindowBuilder};

type R = MockRuntime;

const COMMANDS: &[&str] = &[
    "menu|new", "menu|append", "menu|prepend", "menu|insert", "menu|remove", "menu|remove_at", "menu|items", "menu|get",
    "menu|popup", "menu|create_default", "menu|set_as_app_menu", "menu|set_as_window_menu", "menu|text", "menu|set_text",
    "menu|is_enabled", "menu|set_enabled", "menu|set_accelerator", "menu|set_as_windows_menu_for_nsapp",
    "menu|set_as_help_menu_for_nsapp", "menu|is_checked", "menu|set_checked", "menu|set_icon",
    "tray|new", "tray|get_by_id", "tray|remove_by_id", "tray|set_icon", "tray|set_menu", "tray|set_tooltip", "tray|set_title",
    "tray|set_visible", "tray|set_temp_dir_path", "tray|set_icon_as_template", "tray|set_icon_with_as_template",
    "tray|set_show_menu_on_left_click", "resources|close", "image|new",
];

struct Scenario {
    app: App<R>,
    view: WebviewWindow<R>,
    /// The resource ids, which are random. The first one is $1.
    rids: Vec<u64>,
}

impl Scenario {
    fn new() -> Self {
        let mut context = mock_context(noop_assets());
        for command in COMMANDS {
            context.runtime_authority_mut().__allow_command(format!("plugin:{command}"), tauri::utils::acl::ExecutionContext::Local);
        }
        let app = mock_builder().enable_macos_default_menu(false).build(context).unwrap();
        let view = WebviewWindowBuilder::new(&app, "main", Default::default()).build().unwrap();
        Self { app, view, rids: Vec::new() }
    }

    fn arguments(&self, value: &mut Value) {
        match value {
            Value::String(s) => {
                if let Some(n) = s.strip_prefix('$') {
                    let n: usize = n.parse().unwrap();
                    *value = (*self.rids.get(n - 1).unwrap_or_else(|| panic!("there is no ${n} yet"))).into();
                }
            }
            Value::Array(items) => items.iter_mut().for_each(|v| self.arguments(v)),
            Value::Object(items) => items.values_mut().for_each(|v| self.arguments(v)),
            _ => {}
        }
    }

    fn answer(&mut self, value: &mut Value) {
        match value {
            Value::Number(n) => {
                let n = n.as_u64().unwrap();
                let i = self.rids.iter().position(|r| *r == n).unwrap_or_else(|| {
                    self.rids.push(n);
                    self.rids.len() - 1
                });
                *value = format!("${}", i + 1).into();
            }
            Value::Array(items) => items.iter_mut().for_each(|v| self.answer(v)),
            _ => {}
        }
    }

    fn invoke(&mut self, command: &str, arguments: &str) {
        let mut arguments: Value = serde_json::from_str(arguments).unwrap();
        self.arguments(&mut arguments);
        let request = InvokeRequest {
            cmd: format!("plugin:{command}"),
            callback: CallbackFn(0),
            error: CallbackFn(1),
            url: "tauri://localhost".parse().unwrap(),
            body: InvokeBody::Json(arguments),
            headers: Default::default(),
            invoke_key: INVOKE_KEY.to_string(),
        };
        match get_ipc_response(&self.view, request) {
            Ok(InvokeResponseBody::Json(text)) => {
                let mut value = serde_json::from_str(&text).unwrap();
                self.answer(&mut value);
                println!("  ok {value}");
            }
            Ok(_) => panic!("bytes"),
            Err(error) => {
                let mut text = error.to_string();
                for (i, rid) in self.rids.iter().enumerate() {
                    text = text.replace(&format!("resource id {rid} "), &format!("resource id ${} ", i + 1));
                }
                println!("  error {text}");
            }
        }
    }
}

fn image(seed: u8) -> Image<'static> {
    Image::new_owned(vec![seed, 0, 0, 255], 1, 1)
}

fn about() -> AboutMetadata<'static> {
    AboutMetadataBuilder::new()
        .name(Some("n"))
        .version(Some("1"))
        .short_version(Some("s"))
        .authors(Some(vec!["a".into(), "b".into()]))
        .comments(Some("c"))
        .copyright(Some("(c)"))
        .license(Some("l"))
        .website(Some("w"))
        .website_label(Some("wl"))
        .credits(Some("cr"))
        .icon(Some(image(9)))
        .build()
}

fn kind(item: &MenuItemKind<R>) -> String {
    let name = match item {
        MenuItemKind::MenuItem(_) => "MenuItem",
        MenuItemKind::Submenu(_) => "Submenu",
        MenuItemKind::Predefined(_) => "Predefined",
        MenuItemKind::Check(_) => "Check",
        MenuItemKind::Icon(_) => "Icon",
    };
    format!("{name} {:?}", item.id().0)
}

fn kinds(items: &[MenuItemKind<R>]) {
    println!("  items {}", items.iter().map(kind).collect::<Vec<_>>().join(", "));
}

fn result<T>(what: &str, result: tauri::Result<T>) -> Option<T> {
    match result {
        Ok(value) => {
            println!("  {what} ok");
            Some(value)
        }
        Err(error) => {
            println!("  {what} error {:?}", error.to_string());
            None
        }
    }
}

macro_rules! all_predefined {
    ($b:expr, plain) => {
        $b.separator().copy().cut().paste().select_all().undo().redo().minimize().maximize().fullscreen().hide().hide_others()
            .show_all().close_window().quit().about(None).services().bring_all_to_front()
    };
    ($b:expr, text) => {
        $b.copy_with_text("copy").cut_with_text("cut").paste_with_text("paste").select_all_with_text("select all").undo_with_text("undo")
            .redo_with_text("redo").minimize_with_text("minimize").maximize_with_text("maximize").fullscreen_with_text("fullscreen")
            .hide_with_text("hide").hide_others_with_text("hide others").show_all_with_text("show all")
            .close_window_with_text("close window").quit_with_text("quit").about_with_text("about", Some(about()))
            .services_with_text("services").bring_all_to_front_with_text("front")
    };
}

/// What has no command.
fn api(app: &App<R>, name: &str) {
    match name {
        "menu builder" => {
            let extra = MenuItemBuilder::new("extra").id("x").enabled(false).accelerator("CmdOrCtrl+Shift+X").build(app).unwrap();
            let menu = all_predefined!(MenuBuilder::new(app).id("m").text("t", "T").check("c", "C"), plain)
                .icon("i", "I", image(1))
                .native_icon("n", "N", NativeIcon::Folder)
                .item(&extra)
                .items(&[&extra])
                .build();
            let menu = result("build", menu).unwrap();
            println!("  id {:?}", menu.id().0);
            kinds(&menu.items().unwrap());
        }
        "submenu builder" => {
            let menu = all_predefined!(SubmenuBuilder::with_id(app, "s", "S").enabled(false).submenu_icon(image(2)), text).build();
            kinds(&result("build", menu).unwrap().items().unwrap());
            result("native", SubmenuBuilder::new(app, "S").id("s2").submenu_native_icon(NativeIcon::Add).build());
            result("bad icon", SubmenuBuilder::with_id(app, "s3", "S").submenu_icon(Image::new_owned(vec![1], 1, 1)).build());
        }
        "item builders" => {
            let a = result("item", MenuItemBuilder::with_id("a", "A").build(app)).unwrap();
            let c = CheckMenuItemBuilder::with_id("c", "C").checked(false).enabled(false).accelerator("Alt+F4").build(app);
            let c = result("check", c).unwrap();
            let c2 = result("check default", CheckMenuItemBuilder::new("C").id("c2").build(app)).unwrap();
            let i = IconMenuItemBuilder::with_id("i", "I").icon(image(3)).accelerator("nonsense").build(app);
            let i = result("icon", i).unwrap();
            let i2 = IconMenuItemBuilder::new("I").id("i2").icon(image(3)).native_icon(NativeIcon::Remove).accelerator("F5").build(app);
            let i2 = result("icon then native", i2).unwrap();
            let i3 = IconMenuItemBuilder::with_id("i3", "I").native_icon(NativeIcon::Remove).icon(image(3)).enabled(false).build(app);
            let i3 = result("native then icon", i3).unwrap();
            let i4 = result("no icon", IconMenuItemBuilder::with_id("i4", "I").build(app)).unwrap();
            let off = result("submenu off", SubmenuBuilder::with_id(app, "s", "S").enabled(false).build()).unwrap();
            let on = result("submenu", SubmenuBuilder::with_id(app, "s2", "S").build()).unwrap();
            let items: [&dyn IsMenuItem<R>; 9] = [&a, &c, &c2, &i, &i2, &i3, &i4, &off, &on];
            result("menu", Menu::with_id_and_items(app, "m", &items));
            println!("  end");
        }
        "menu methods" => {
            let a = MenuItem::with_id(app, "a", "A", true, None::<&str>).unwrap();
            let b = CheckMenuItem::with_id(app, "b", "B", true, true, Some("Ctrl+B")).unwrap();
            let c = IconMenuItem::with_id_and_native_icon(app, "c", "C", true, Some(NativeIcon::Home), None::<&str>).unwrap();
            let d = PredefinedMenuItem::separator(app).unwrap();
            let menu = Menu::with_id_and_items(app, "m", &[&a]).unwrap();
            result("append", menu.append_items(&[&b, &c]));
            result("prepend", menu.prepend_items(&[&c, &d]));
            result("insert", menu.insert_items(&[&a, &b], 1));
            kinds(&menu.items().unwrap());
            println!("  get {:?}", menu.get("b").as_ref().map(kind));
            println!("  get nothing {:?}", menu.get("z").as_ref().map(kind));
            println!("  remove_at {:?}", menu.remove_at(0).unwrap().as_ref().map(kind));
            println!("  remove_at nothing {:?}", menu.remove_at(99).unwrap().as_ref().map(kind));
            result("remove", menu.remove(&a));
            result("remove", menu.remove(&a));
            result("remove again", menu.remove(&a));
            result("into itself", {
                let sub = Submenu::with_id(app, "s", "S", true).unwrap();
                sub.append(&sub)
            });
            println!("  text {:?} {:?} {:?} {:?}", a.text().unwrap(), b.text().unwrap(), c.text().unwrap(), d.text().unwrap());
            println!("  enabled {} checked {}", a.is_enabled().unwrap(), b.is_checked().unwrap());
            result("icon", c.set_icon(Some(image(4))));
            result("bad icon", c.set_icon(Some(Image::new_owned(vec![1, 2, 3], 1, 1))));
            result("no native icon", c.set_native_icon(None));
            println!("  end");
        }
        "clones" => {
            let a = MenuItem::with_id(app, "a", "A", true, None::<&str>).unwrap();
            let menu = Menu::with_id_and_items(app, "m", &[&a]).unwrap();
            let clone = menu.clone();
            drop(a);
            println!("  item dropped");
            drop(menu);
            println!("  menu dropped");
            drop(clone);
            println!("  clone dropped");
        }
        "application menu" => {
            let first = Menu::with_id(app, "first").unwrap();
            let second = Menu::with_id(app, "second").unwrap();
            println!("  before {:?}", app.menu().map(|m| m.id().0.clone()));
            println!("  set {:?}", app.set_menu(first).unwrap().map(|m| m.id().0.clone()));
            println!("  now {:?}", app.menu().map(|m| m.id().0.clone()));
            println!("  set {:?}", app.set_menu(second).unwrap().map(|m| m.id().0.clone()));
            result("hide", app.hide_menu());
            result("show", app.show_menu());
            println!("  remove {:?}", app.remove_menu().unwrap().map(|m| m.id().0.clone()));
            println!("  remove {:?}", app.remove_menu().unwrap().map(|m| m.id().0.clone()));
        }
        "default menu" => {
            let menu = Menu::default(app.handle()).unwrap();
            for item in menu.items().unwrap() {
                println!("  {} {:?}", kind(&item), item.as_submenu().unwrap().text().unwrap());
                kinds(&item.as_submenu().unwrap().items().unwrap());
            }
            app.set_menu(menu).unwrap();
            app.remove_menu().unwrap();
        }
        "tray" => {
            let menu = Menu::with_id(app, "m").unwrap();
            let tray = TrayIconBuilder::with_id("t")
                .menu(&menu)
                .icon(image(5))
                .tooltip("tip")
                .title("title")
                .temp_dir_path("dir")
                .icon_as_template(true)
                .show_menu_on_left_click(false)
                .on_menu_event(|_, _| {})
                .on_tray_icon_event(|_, _| {})
                .build(app)
                .unwrap();
            drop(menu);
            println!("  id {:?} found {} {}", tray.id().0, app.tray_by_id("t").is_some(), app.tray_by_id("u").is_some());
            println!("  rect {}", serde_json::to_string(&tray.rect().unwrap()).unwrap());
            result("menu", tray.set_menu(None::<Menu<R>>));
            result("tooltip", tray.set_tooltip(None::<&str>));
            result("bad icon", tray.set_icon(Some(Image::new_owned(vec![1, 2, 3], 1, 1))));
            result("icon", tray.set_icon(None));
            drop(tray);
            println!("  dropped");
            println!("  removed {}", app.remove_tray_by_id("t").is_some());
            println!("  removed {}", app.remove_tray_by_id("t").is_some());
            result("bad icon", TrayIconBuilder::with_id("v").icon(Image::new_owned(vec![1, 2, 3, 4], 1, 2)).build(app));
            let tray = TrayIconBuilder::with_id("w").menu_on_left_click(false).build(app).unwrap();
            drop(tray);
            println!("  dropped");
            println!("  there {}", app.tray_by_id("w").is_some());
        }
        "events" => {
            use tray_icon as native;
            let id = || native::TrayIconId::new("t");
            let position = tauri::PhysicalPosition::new(1.5, -2.0);
            let rect = native::Rect { position: tauri::PhysicalPosition::new(3.7, -4.7), size: tauri::PhysicalSize::new(5, 6) };
            use native::{MouseButton as B, MouseButtonState as S, TrayIconEvent as E};
            for event in [
                E::Click { id: id(), position, rect, button: B::Left, button_state: S::Up },
                E::Click { id: id(), position, rect, button: B::Right, button_state: S::Down },
                E::DoubleClick { id: id(), position, rect, button: B::Middle },
                E::Enter { id: id(), position, rect },
                E::Move { id: id(), position, rect },
                E::Leave { id: id(), position, rect },
            ] {
                println!("  {}", serde_json::to_string(&TrayIconEvent::from(event)).unwrap());
            }
        }
        _ => panic!("api {name}"),
    }
}

fn main() {
    let text = std::fs::read_to_string(std::env::args().nth(1).unwrap()).unwrap();
    let mut scenario = None;
    for line in text.lines().filter(|l| !l.is_empty() && !l.starts_with('#')) {
        println!("{line}");
        if line.starts_with("scenario ") {
            // The one before is left alone, as its end is not part of the recording.
            std::mem::forget(scenario.replace(Scenario::new()));
        } else if let Some(name) = line.strip_prefix("api ") {
            api(&scenario.as_ref().unwrap().app, name);
        } else {
            let (command, arguments) = line.split_once(' ').unwrap();
            scenario.as_mut().unwrap().invoke(command, arguments);
        }
    }
    std::mem::forget(scenario);
}
