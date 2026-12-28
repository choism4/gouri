#[derive(serde::Serialize, serde::Deserialize)]
#[serde(deny_unknown_fields)]
struct PlatformView {
    title: String,
    #[cfg(any(target_os = "ios", target_os = "android"))]
    compact: bool,
    #[cfg(all(not(target_os = "ios"), any(unix, windows)))]
    #[serde(alias = "old_width")]
    width: u16,
    #[cfg(not(any(windows, target_os = "macos", target_os = "linux")))]
    phone: Option<String>,
    #[cfg(any(target_os = "linux", windows, target_os = "macos"))]
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    tags: Vec<String>,
}

#[tauri::command]
fn echo_rgba(value: [u8; 4]) -> [u8; 4] {
    value
}

type Point = [i8; 2];

#[derive(serde::Serialize, serde::Deserialize)]
struct Route {
    origin: Point,
    steps: Vec<[u16; 2]>,
    color: Option<[u8; 3]>,
    matrix: [[f32; 2]; 2],
    empty: [i32; 0],
}

#[tauri::command]
fn echo_route(value: Route) -> Route {
    value
}

#[tauri::command]
fn echo_pair(value: (String, i8)) -> Result<(String, i8), String> {
    Ok(value)
}

type Pixel = ([u8; 3], Option<u8>);

#[derive(serde::Serialize, serde::Deserialize)]
struct Layers {
    pixels: Vec<Pixel>,
    marker: (bool,),
    path: ((f32, f32), Vec<u8>, Option<String>),
}

#[tauri::command]
fn echo_layers(value: Layers) -> Layers {
    value
}

#[derive(serde::Serialize, serde::Deserialize)]
struct DocumentId(pub u16);

#[derive(serde::Serialize, serde::Deserialize)]
#[serde(transparent)]
struct DisplayName {
    value: String,
}

#[derive(serde::Serialize, serde::Deserialize)]
#[serde(rename = "Coordinate")]
struct MapPoint(pub i8, pub Option<u16>, #[serde(default)] bool);

#[derive(serde::Serialize, serde::Deserialize)]
struct Marker;

#[derive(serde::Serialize, serde::Deserialize)]
struct EmptyTuple();

#[derive(serde::Serialize, serde::Deserialize)]
struct Snapshot {
    title: DisplayName,
    ids: Vec<DocumentId>,
    points: Vec<MapPoint>,
    marker: Marker,
    tuple: EmptyTuple,
}

#[tauri::command]
fn echo_document(value: DocumentId) -> DocumentId {
    value
}
#[tauri::command]
fn echo_display_name(value: DisplayName) -> DisplayName {
    value
}
#[tauri::command]
fn echo_map_point(value: MapPoint) -> MapPoint {
    value
}
#[tauri::command]
fn echo_marker(value: Marker) -> Marker {
    value
}
#[tauri::command]
fn echo_empty_tuple(value: EmptyTuple) -> EmptyTuple {
    value
}
#[tauri::command]
fn echo_snapshot(value: Snapshot) -> Snapshot {
    value
}
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(rename_all = "camelCase")]
enum CanvasEdit {
    Reset,
    #[serde(alias = "zoom", rename = "setScale")]
    Scale(u8),
    Pan(i16, Option<i16>),
    #[serde(rename_all = "camelCase")]
    AddLayer {
        layer_name: String,
        #[serde(alias = "on", default)]
        is_hidden: bool,
        #[serde(default)]
        anchor: Option<MapPoint>,
    },
    Update(DisplayName),
    Empty(),
    Named {},
}
#[tauri::command]
fn echo_canvas_edit(value: CanvasEdit) -> CanvasEdit {
    value
}
#[derive(serde::Serialize, serde::Deserialize)]
struct ResizeInfo {
    width: u16,
    #[serde(default)]
    smooth: bool,
}
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
enum Action {
    Ready,
    MoveTo { x: i8, y: Option<i8> },
    Resize(ResizeInfo),
    #[serde(other)]
    Other,
}
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(tag = "kind", content = "value", rename_all = "camelCase")]
enum Reply {
    Done,
    SetSize(u16),
    Label(Option<String>),
    Move(i8, bool),
    Point { x: i8, y: Option<i8> },
}
#[tauri::command]
fn echo_action(value: Action) -> Action {
    value
}
#[tauri::command]
fn echo_reply(value: Reply) -> Reply {
    value
}
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(tag="type", rename = "Report", deny_unknown_fields, rename_all="snake_case")]
enum DisplayAction {
    #[serde(alias="r")]
    Ready,
    Load { path: String },
}
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(tag="type",content="data",rename_all="snake_case",deny_unknown_fields)]
enum StrictReply {
    Ready,
    Upload { file: String },
    Count(u8),
}
#[tauri::command]
fn echo_display_action(value: DisplayAction) -> DisplayAction { value }
#[tauri::command]
fn echo_strict_reply(value: StrictReply) -> StrictReply { value }
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(untagged, rename="Item")]
enum IncomingItem {
    Missing,
    Legacy(u8),
    Id(DocumentId),
    Text(DisplayName),
    Position(i8, Option<i8>),
    Link { url: String, #[serde(default)] auto_open: bool },
    File { path: String },
}

#[derive(serde::Serialize, serde::Deserialize)]
#[serde(untagged)]
enum Search {
    Id { id:u8, #[serde(default)] count: u8 },
    Query { term: String, #[serde(default)] page: u16 },
    Flags(Vec<bool>),
}

#[derive(serde::Serialize, serde::Deserialize)]
#[serde(rename_all="camelCase")]
enum Fallback {
    Enabled,
    Item(u8),
    #[serde(untagged)]
    Legacy(String),
}
#[tauri::command]
fn echo_input(value: IncomingItem) -> IncomingItem { value }
#[tauri::command]
fn echo_search(value: Search) -> Search { value }
#[tauri::command]
fn echo_fallback(value: Fallback) -> Fallback { value }


#[derive(serde::Serialize, serde::Deserialize)]
#[serde(untagged, deny_unknown_fields)]
enum Content {
    Record { key: String, #[serde(default)] enabled: bool },
    Empty(),
    Missing,
    Args(Option<String>, #[serde(default)] bool),
    Fallback { #[serde(alias="q")] query: String },
}

#[derive(serde::Serialize, serde::Deserialize)]
#[serde(tag="kind",rename_all="camelCase")]
enum Source {
    File { path: String },
    Empty,
    #[serde(untagged)]
    Old { path: String, #[serde(default)] hidden: bool },
    #[serde(untagged)]
    Missing,
}
#[tauri::command]
fn echo_content(value: Content) -> Content { value }
#[tauri::command]
fn echo_source(value: Source) -> Source { value }
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(deny_unknown_fields, rename_all(serialize = "camelCase", deserialize = "snake_case"))]
struct Directional {
    display_name: String,
    #[serde(rename(serialize="postId",deserialize="doc_id"),alias="legacy-id")]
    key: u8,
    #[serde(rename(deserialize="args"))]
    request_args: Option<bool>,
    #[serde(default,rename(serialize="done"))]
    is_done: bool,
}
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(rename_all="SCREAMING-KEBAB-CASE")]
struct BuildData {
    app_id: String,
    #[serde(rename(serialize="ts"))]
    start_time: u32,
}
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(rename_all="PascalCase")]
struct Metadata {
    app_url: String,
    user_id: u16,
    os_version: String,
}
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(rename_all(serialize="UPPERCASE",deserialize="kebab-case"))]
enum ServiceMode {
    ReadOnly,
    #[serde(rename(serialize="RUN",deserialize="write-now"),alias="old")]
    Write,
    #[serde(rename(serialize="NONE"))]
    NoOp,
}
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(tag="action",rename_all(serialize="camelCase",deserialize="SCREAMING_SNAKE_CASE"),rename_all_fields(serialize="camelCase",deserialize="kebab-case"))]
enum DocumentAction {
    ClearList,
    #[serde(rename(serialize="open",deserialize="VIEW"),alias="SHOW")]
    OpenFile { file_name:String, #[serde(default)] read_only:bool },
    #[serde(rename_all(deserialize="UPPERCASE"))]
    AddPage { page_id:u16 },
}
#[tauri::command]
fn echo_direction(value: Directional) -> Directional { value }
#[tauri::command]
fn echo_build_data(value: BuildData) -> BuildData { value }
#[tauri::command]
fn echo_metadata(value: Metadata) -> Metadata { value }
#[tauri::command]
fn echo_service_mode(value: ServiceMode) -> ServiceMode { value }
#[tauri::command]
fn echo_document_action(value: DocumentAction) -> DocumentAction { value }

#[derive(serde::Serialize,serde::Deserialize)]
#[serde(deny_unknown_fields)]
struct Labels {
    #[serde(rename="a,b")]
    pair: String,
    #[serde(rename="-",skip_serializing_if="Option::is_none")]
    dash: Option<u16>,
    #[serde(rename="")]
    blank: bool,
    #[serde(rename="👋")]
    greeting: Option<String>,
    #[serde(rename="say\"hi")]
    quoted: Option<i8>,
    #[serde(rename="a\\b")]
    slashed: Option<u8>,
    #[serde(rename="x`x")]
    ticks: Option<u8>,
    #[serde(rename="한 글")]
    label: Option<String>,
}
#[derive(serde::Serialize,serde::Deserialize)]
struct Directive {
    #[serde(rename(serialize="events,omitempty",deserialize="updates"))]
    changes: Vec<u16>,
    #[serde(rename="path,name",alias="path",skip_serializing_if="String::is_empty")]
    file: String,
    #[serde(rename(serialize="🗓",deserialize=""))]
    day: i16,
    #[serde(rename="attrs!",flatten)]
    properties: std::collections::BTreeMap<String,String>,
}
#[derive(serde::Serialize,serde::Deserialize)]
struct Score {
    #[serde(rename="top,score")]
    points: u16,
    #[serde(rename="-")]
    level: u8,
    #[serde(rename="😃",skip_serializing_if="Option::is_none")]
    note: Option<String>,
}
#[tauri::command]
fn echo_labels(value: Labels) -> Labels { value }
#[tauri::command]
fn echo_directive(value: Directive) -> Directive { value }
#[tauri::command]
fn echo_score(value: Score) -> Score { value }

#[derive(serde::Serialize, serde::Deserialize)]
#[serde(deny_unknown_fields)]
struct Preview {
    id: u16,
    #[cfg(feature="labels")]
    title: String,
    #[cfg(not(feature="labels"))]
    caption: String,
    #[cfg(all(feature="default", any(feature="history", feature="preview")))]
    icons: Vec<u8>,
    #[cfg(feature="history")]
    history: u32,
    #[cfg(all(not(feature="history"),any(target_pointer_width="64",target_pointer_width="32")))]
    next: Option<String>,
}
#[tauri::command]
fn echo_preview(value: Preview) -> Preview { value }
#[cfg(feature="labels")]
#[tauri::command]
fn echo_label(value: String) -> String { value }
#[tauri::command]
fn echo_future(value: u8) -> u8 { value }

#[derive(serde::Serialize, serde::Deserialize)]
struct ConditionalPage {
    title: String,
    #[cfg_attr(feature="labels", cfg(feature="history"))]
    previous: u8,
    #[cfg_attr(not(feature="history"), cfg_attr(feature="labels", cfg(feature="preview")))]
    visible: bool,
    #[cfg_attr(feature="history", cfg(test))]
    current: u16,
}

#[tauri::command]
fn echo_conditional_page(value: ConditionalPage) -> ConditionalPage { value }

type Glyph = char;

#[derive(serde::Serialize, serde::Deserialize)]
struct Letter {
    symbol: Glyph,
    code: Option<char>,
    #[serde(default)]
    marker: char,
}

#[tauri::command]
fn echo_glyph(value: char) -> char { value }

#[tauri::command]
fn echo_letters(value: Vec<Option<Glyph>>) -> Vec<Option<Glyph>> { value }

#[tauri::command]
fn echo_letter(value: Letter) -> Letter { value }

#[tauri::command]
fn echo_glyph_map(value: std::collections::BTreeMap<Glyph, char>) -> std::collections::BTreeMap<Glyph, char> { value }

#[derive(serde::Serialize, serde::Deserialize)]
struct PlainOrder {
    zebra: String,
    mango: String,
    apple: String,
}

#[derive(serde::Serialize, serde::Deserialize)]
#[serde(deny_unknown_fields)]
struct CheckedOrder {
    zebra: String,
    mango: String,
    apple: String,
}

#[tauri::command]
fn echo_plain_order(value: PlainOrder) -> PlainOrder { value }

#[tauri::command]
fn echo_checked_order(value: CheckedOrder) -> CheckedOrder { value }

#[tauri::command]
fn echo_map_order(value: std::collections::BTreeMap<String,String>) -> std::collections::BTreeMap<String,String> { value }

#[tauri::command]
fn echo_json_order(value: serde_json::Value) -> serde_json::Value { value }


#[derive(serde::Serialize, serde::Deserialize)]
struct Envelope<T> {
    value: T,
    #[serde(default)]
    note: Option<String>,
}

#[derive(serde::Serialize, serde::Deserialize)]
struct RecordPair<Left, Right> {
    first: Left,
    second: Right,
}

#[derive(serde::Serialize, serde::Deserialize)]
struct BadgeRow {
    name: String,
    index: u8,
}

#[derive(serde::Serialize, serde::Deserialize)]
struct Ticket<T>(T);

type RowList = Envelope<Vec<BadgeRow>>;

#[tauri::command]
fn echo_counted(value: Envelope<u8>) -> Envelope<u8> { value }

#[tauri::command]
fn echo_named(value: Envelope<String>) -> Envelope<String> { value }

#[tauri::command]
fn echo_row_list(value: RowList) -> RowList { value }

#[tauri::command]
fn echo_row_pair(value: RecordPair<BadgeRow, Option<char>>) -> RecordPair<BadgeRow, Option<char>> { value }

#[tauri::command]
fn echo_nested_row(value: Vec<Envelope<RecordPair<u16, String>>>) -> Vec<Envelope<RecordPair<u16, String>>> { value }

#[tauri::command]
fn echo_ticket(value: Ticket<Envelope<Option<u8>>>) -> Ticket<Envelope<Option<u8>>> { value }

#[derive(serde::Serialize, serde::Deserialize)]
struct Bucket<Item = u8> {
    item: Item,
}

#[derive(serde::Serialize, serde::Deserialize)]
struct Versioned<T, V = T> {
    old: T,
    current: V,
}

#[derive(serde::Serialize, serde::Deserialize)]
struct Color<const N: usize>
where [u8; N]: serde::Serialize + serde::de::DeserializeOwned,
{
    channels: [u8; N],
}

#[tauri::command]
fn echo_bucket(value: Bucket) -> Bucket { value }

#[tauri::command]
fn echo_bucket_signed(value: Bucket<i8>) -> Bucket<i8> { value }

#[tauri::command]
fn echo_versioned(value: Versioned<u16>) -> Versioned<u16> { value }

#[tauri::command]
fn echo_color(value: Color<3>) -> Color<3> { value }

#[tauri::command]
fn echo_colors(value: Vec<Color<4>>) -> Vec<Color<4>> { value }


mod payload {
    use super::Envelope as Boxed;
    pub type History<T> = Vec<T>;
    pub type Latest<T> = Boxed<Option<T>>;
    pub type List<T> = History<Latest<T>>;
    pub type Rows<T = u16> = std::collections::BTreeMap<String, History<T>>;
    pub type Fixed<T, const N: usize> = [T; N];
    pub type Fallible<T> = Result<T,String>;
}
use payload::{History as Steps, List as Changes};

#[tauri::command]
fn echo_steps(value: Steps<u8>) -> payload::History<u8> { value }

use std::{collections::BTreeSet as Ordered, num::NonZeroU16 as Limit, time::Duration as Span};

#[tauri::command]
fn echo_limits(value: Ordered<Limit>) -> Ordered<Limit> { value }

#[tauri::command]
fn echo_span(value: Span) -> Span { value }

#[tauri::command]
fn echo_epoch(value: Option<std::time::SystemTime>) -> Option<std::time::SystemTime> { value }

#[tauri::command]
fn echo_char_steps(value: Steps<char>) -> Steps<char> { value }

#[tauri::command]
fn echo_changes(value: Changes<i16>) -> Changes<i16> { value }

#[tauri::command]
fn echo_rows(value: payload::Rows) -> payload::Rows { value }

#[tauri::command]
fn echo_fixed_bytes(value: payload::Fixed<u8, 2>) -> payload::Fixed<u8, 2> { value }

#[tauri::command]
fn echo_fallible(value: payload::Latest<u16>) -> payload::Fallible<payload::Latest<u16>> { Ok(value) }

mod generic {
    use super::Envelope as Data;

    #[derive(serde::Serialize, serde::Deserialize)]
    #[serde(tag="kind",content="data",rename_all="snake_case")]
    pub enum Outcome<T, E = String> {
        Pending,
        #[serde(alias="success")]
        Complete(T),
        Error { reason: E, #[serde(default)] retry: bool },
        History(Vec<Data<T>>, Option<T>),
    }

    #[derive(serde::Serialize, serde::Deserialize)]
    #[serde(untagged)]
    pub enum SingleOrMany<T> {
        Single(T),
        Many(Vec<T>),
    }

    #[derive(serde::Serialize, serde::Deserialize)]
    pub enum Node<T> {
        Leaf(T),
        Branch(Vec<Node<T>>),
    }
}
use generic::{Outcome as ReplyOf, SingleOrMany};

#[tauri::command]
fn echo_outcome(value: ReplyOf<u8>) -> generic::Outcome<u8> { value }

#[tauri::command]
fn echo_fault_code(value: ReplyOf<String,u16>) -> ReplyOf<String,u16> { value }

#[tauri::command]
fn echo_many(value: SingleOrMany<char>) -> SingleOrMany<char> { value }

#[tauri::command]
fn echo_tree(value: generic::Node<i8>) -> generic::Node<i8> { value }

mod left {
    #[derive(serde::Serialize,serde::Deserialize)]
    #[serde(rename_all="snake_case")]
    pub enum Phase { InProgress, Done }
    pub type Code = u8;
    #[derive(serde::Serialize,serde::Deserialize)]
    pub struct Row { pub code: Code, pub phase: Phase }
}

mod right {
    #[derive(serde::Serialize,serde::Deserialize)]
    #[serde(tag="status",rename_all="lowercase")]
    pub enum Phase { Idle, Waiting { level: Code } }
    pub type Code = i16;
    #[derive(serde::Serialize,serde::Deserialize)]
    pub struct Row { pub code: Code, pub phase: Phase }
}

mod kinds {
    pub use super::left::{Phase as LeftPhase,Code as LeftCode};
    pub use super::right::{Phase as RightPhase,Code as RightCode};
}
use kinds::*;

#[tauri::command]
fn echo_left_phase(value: LeftPhase) -> left::Phase { value }
#[tauri::command]
fn echo_right_phase(value: RightPhase) -> right::Phase { value }
#[tauri::command]
fn echo_left_code(value: LeftCode) -> left::Code { value }
#[tauri::command]
fn echo_right_code(value: RightCode) -> right::Code { value }
#[tauri::command]
fn echo_left_row(value: left::Row) -> left::Row { value }
#[tauri::command]
fn echo_right_row(value: right::Row) -> right::Row { value }

mod shared {
    pub use tauri::{LogicalPosition as Point, Size as Extent, Theme as Mode};
    pub use tauri::window::Color as Tint;
    pub use std::collections::BTreeSet as Hosts;
    pub use std::net::IpAddr as Address;
}

use shared::{Extent, Hosts, Mode};

#[derive(serde::Deserialize, serde::Serialize)]
struct ViewSpec {
    size: Extent,
    origin: shared::Point<f64>,
    limits: tauri::WindowSizeConstraints,
    tint: shared::Tint,
    mode: Mode,
    effect: tauri::window::Effect,
    target: tauri::EventTarget,
    page: tauri::WebviewUrl,
    base: tauri::path::BaseDirectory,
    file: tauri::path::SafePathBuf,
    endpoint: tauri::Url,
    hosts: Hosts<shared::Address>,
    label: std::ffi::CString,
    number: serde_json::Number,
    offset: Option<i128>,
    keys: std::collections::BTreeMap<u128, u8>,
}

#[tauri::command]
fn echo_view_spec(value: ViewSpec) -> ViewSpec { value }

#[tauri::command]
fn echo_wide(value: i128) -> i128 { value }

#[tauri::command]
fn echo_window_config(value: tauri::utils::config::WindowConfig) -> tauri::utils::config::WindowConfig {
    value
}

#[tauri::command]
fn echo_effects(value: Vec<tauri::utils::config::WindowEffectsConfig>) -> Vec<tauri::utils::config::WindowEffectsConfig> {
    value
}

#[tauri::command]
fn echo_config(value: tauri::Config) -> tauri::Config {
    value
}

use tauri::utils::config::{AppConfig, BuildConfig, BundleConfig, PluginConfig, SecurityConfig};

#[tauri::command]
fn echo_app_config(value: AppConfig) -> AppConfig {
    value
}

#[tauri::command]
fn echo_build_config(value: BuildConfig) -> BuildConfig {
    value
}

#[tauri::command]
fn echo_bundle_config(value: BundleConfig) -> BundleConfig {
    value
}

#[tauri::command]
fn echo_security_config(value: SecurityConfig) -> SecurityConfig {
    value
}

#[tauri::command]
fn echo_plugin_config(value: PluginConfig) -> PluginConfig {
    value
}

#[tauri::command]
fn read_security(app: tauri::AppHandle) -> SecurityConfig {
    use tauri::Manager;
    app.config().app.security.clone()
}

#[tauri::command]
fn read_config(app: tauri::AppHandle) -> tauri::Config {
    use tauri::Manager;
    app.config().clone()
}

#[tauri::command]
fn current_screen(window: tauri::Window) -> Result<Option<tauri::Monitor>, String> {
    window.current_monitor().map_err(|e| e.to_string())
}

#[tauri::command]
fn primary_screen(window: tauri::WebviewWindow) -> Result<Option<tauri::window::Monitor>, String> {
    window.primary_monitor().map_err(|e| e.to_string())
}

#[tauri::command]
fn screen_at(window: tauri::Window, x: f64, y: f64) -> Result<Option<tauri::Monitor>, String> {
    window.monitor_from_point(x, y).map_err(|e| e.to_string())
}

#[tauri::command]
fn screens(window: tauri::Window) -> Result<Vec<tauri::Monitor>, String> {
    window.available_monitors().map_err(|e| e.to_string())
}

#[tauri::command]
fn selection(x: i32) -> tauri::PhysicalRect<i32, u32> {
    tauri::PhysicalRect {
        position: tauri::PhysicalPosition::new(x, -5),
        size: tauri::PhysicalSize::new(3_000_000_000, 85),
    }
}

#[derive(serde::Serialize)]
struct IconPixels {
    width: u32,
    height: u32,
    rgba: Vec<u8>,
}

#[tauri::command]
fn read_icon(webview: tauri::Webview, value: tauri::image::JsImage) -> Result<IconPixels, String> {
    use tauri::Manager;
    if matches!(value, tauri::image::JsImage::Path { .. }) {
        return Err("paths disabled".into());
    }
    let table = webview.resources_table();
    let image = value.into_img(&table).map_err(|e| e.to_string())?;
    Ok(IconPixels { width: image.width(), height: image.height(), rgba: image.rgba().to_vec() })
}

#[tauri::command]
fn icon_input(value: tauri::image::JsImage, task: tauri::window::ProgressBarState) -> String {
    use tauri::image::JsImage;
    let kind = match value {
        JsImage::Path { .. } => "path",
        JsImage::Bytes { .. } => "bytes",
        JsImage::Resource { .. } => "resource",
        JsImage::Rgba { .. } => "rgba",
        _ => "other",
    };
    format!("{}/{}", kind, task.progress.unwrap_or_default())
}

#[derive(serde::Deserialize)]
struct WindowRequest {
    signal: tauri::UserAttentionType,
    position: tauri::Position,
    gap: tauri::PixelUnit,
    sizes: [Extent; 2],
    state: tauri::window::EffectState,
    address: shared::Address,
    socket: std::net::SocketAddrV6,
    count: std::num::NonZeroU16,
    token: std::num::NonZeroU128,
}

#[tauri::command]
fn window_request(value: WindowRequest, direct: tauri::UserAttentionType) -> String {
    format!("{:?}/{:?}", value.signal, direct)
}

#[tauri::command]
fn echo_view(value: PlatformView) -> PlatformView {
    value
}

#[derive(Default, serde::Serialize, serde::Deserialize)]
#[serde(rename_all = "snake_case")]
enum Theme {
    #[serde(alias = "white", alias = "original")]
    Light,
    #[serde(rename = "night", alias = "black")]
    Dark,
    #[default]
    FollowSystem,
    OLEDMode,
}
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(rename_all = "camelCase")]
enum Layout {
    TwoColumn,
    Compact,
    #[serde(other)]
    Unknown,
}
#[derive(serde::Serialize, serde::Deserialize)]
enum Flag {
    On = 1,
    Off = 2,
}
#[derive(serde::Serialize, serde::Deserialize)]
struct Palette {
    #[serde(default)]
    theme: Theme,
    #[serde(default = "starting_layout")]
    layout: Layout,
    override_theme: Option<Theme>,
    flags: Vec<Flag>,
}
fn starting_layout() -> Layout {
    Layout::TwoColumn
}
#[tauri::command]
fn echo_theme(value: Theme) -> Theme {
    value
}
#[tauri::command]
fn echo_layout(value: Layout) -> Layout {
    value
}
#[tauri::command]
fn echo_palette(value: Palette) -> Palette {
    value
}
#[derive(serde::Serialize, serde::Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
struct Preferences {
    #[serde(alias = "user_name", alias = "label")]
    display_name: String,
    #[serde(default)]
    notifications: bool,
    #[serde(default = "enabled_by_default")]
    sync_in_background: bool,
    #[serde(default = "keep_days")]
    days: u16,
    #[serde(default = "layout")]
    reader_layout: String,
    #[serde(default)]
    tags: Vec<String>,
    #[serde(default)]
    flags: std::collections::BTreeMap<String, bool>,
    #[serde(default, alias = "max_bytes", skip_serializing_if = "Option::is_none")]
    limit: Option<u8>,
}

fn enabled_by_default() -> bool {
    true
}
fn keep_days() -> u16 {
    30
}
fn layout() -> String {
    "comfortable".to_owned()
}

#[derive(Default, serde::Serialize, serde::Deserialize)]
#[serde(default)]
struct Display {
    zoom: u8,
    title: String,
    items: Vec<u32>,
    labels: std::collections::BTreeMap<String, String>,
}

#[derive(serde::Serialize, serde::Deserialize)]
struct Filter {
    #[serde(alias = "q", skip_serializing)]
    query: String,
    #[serde(skip_deserializing)]
    cached: bool,
    #[serde(default)]
    limit: u8,
    #[serde(flatten)]
    rest: std::collections::BTreeMap<String, serde_json::Value>,
}

#[tauri::command]
fn echo_preferences(value: Preferences) -> Preferences {
    value
}
#[tauri::command]
fn echo_display(value: Display) -> Display {
    value
}
#[tauri::command]
fn echo_filter(mut value: Filter) -> Filter {
    value.cached = value.query == "cached";
    value
}
#[tauri::command]
fn echo_profiles(value: Vec<Preferences>) -> Vec<Preferences> {
    value
}
#[derive(serde::Serialize, serde::Deserialize)]
struct Record {
    name: String,
    score: Option<i32>,
}
#[tauri::command(rename = "open-item", rename_all = "snake_case")]
fn open_record(item_id: u32, note: Option<String>) -> String {
    format!("{item_id}-{}", note.unwrap_or_default())
}
#[tauri::command]
fn save_item(first_name: String, enabled: bool, count: i32) -> String {
    format!("{first_name}-{enabled}-{count}")
}
#[tauri::command]
fn echo_record(record: Record) -> Record {
    record
}
#[tauri::command]
fn list_bytes(data: Vec<u8>) -> Vec<u8> {
    data
}
#[derive(serde::Serialize, serde::Deserialize)]
struct Packet {
    id: u16,
    body: Vec<u8>,
    tail: Option<Vec<u8>>,
    offsets: Vec<i16>,
    parts: Vec<Vec<u8>>,
}
#[tauri::command]
fn echo_packet(packet: Packet) -> Packet {
    packet
}
#[tauri::command]
fn optional_bytes(data: Option<Vec<u8>>) -> Option<Vec<u8>> {
    data
}
#[tauri::command]
fn echo_parts(parts: Vec<Vec<u8>>) -> Vec<Vec<u8>> {
    parts
}
#[tauri::command]
fn echo_counts(counts: Vec<Option<u32>>) -> Vec<Option<u32>> {
    counts
}
#[tauri::command]
fn echo_sizes(
    sizes: std::collections::BTreeMap<String, u16>,
) -> std::collections::BTreeMap<String, u16> {
    sizes
}
#[tauri::command]
fn inspect_request(request: tauri::ipc::Request<'_>) -> serde_json::Value {
    let header = request
        .headers()
        .get("X-Example")
        .and_then(|v| v.to_str().ok());
    match request.body() {
        tauri::ipc::InvokeBody::Json(value) => {
            serde_json::json!({"kind":"json","value":value,"header":header})
        }
        tauri::ipc::InvokeBody::Raw(value) => {
            serde_json::json!({"kind":"raw","value":value,"header":header})
        }
    }
}
#[tauri::command]
fn raw_reply(request: tauri::ipc::Request<'_>) -> tauri::ipc::Response {
    match request.body() {
        tauri::ipc::InvokeBody::Raw(bytes) => tauri::ipc::Response::new(bytes.to_owned()),
        tauri::ipc::InvokeBody::Json(_) => tauri::ipc::Response::new(vec![1u8, 0, 255]),
    }
}
#[tauri::command]
fn inspect_mixed(name: String, request: tauri::ipc::Request<'_>) -> String {
    let v = request
        .headers()
        .get("x-example")
        .and_then(|v| v.to_str().ok())
        .unwrap_or("");
    format!("{name}:{v}")
}
#[tauri::command]
fn ping() -> String {
    "ready".to_string()
}
#[tauri::command]
fn optional(flag: Option<bool>) -> Option<bool> {
    flag
}
#[tauri::command]
fn reject_value(value: serde_json::Value) -> Result<(), serde_json::Value> {
    Err(value)
}
#[tauri::command]
async fn reject_async() -> Result<String, serde_json::Value> {
    Err(serde_json::json!({"message": "다시 시도", "code": 3}))
}
#[tauri::command]
fn ratio(kind: u8) -> f64 {
    match kind {
        0 => f64::NAN,
        1 => f64::INFINITY,
        2 => f64::NEG_INFINITY,
        _ => 0.125,
    }
}
#[tauri::command]
fn readings() -> Vec<f64> {
    vec![3.5, f64::NAN, 1.25, f64::NEG_INFINITY]
}
#[tauri::command]
fn counts() -> std::collections::HashMap<String, usize> {
    Default::default()
}
#[tauri::command]
fn optional_counts(present: bool) -> Option<std::collections::HashMap<String, usize>> {
    present.then(Default::default)
}
#[tauri::command]
fn flags() -> std::collections::BTreeMap<bool, String> {
    [(true, "yes".to_string()), (false, "no".to_string())].into()
}
#[tauri::command]
fn echo_switches(
    states: std::collections::BTreeMap<bool, u32>,
) -> std::collections::BTreeMap<bool, u32> {
    states
}
#[tauri::command]
fn echo_codes(
    codes: std::collections::BTreeMap<i8, String>,
) -> std::collections::BTreeMap<i8, String> {
    codes
}
#[tauri::command]
fn echo_ports(
    ports: std::collections::BTreeMap<u16, bool>,
) -> std::collections::BTreeMap<u16, bool> {
    ports
}
#[derive(serde::Serialize)]
struct Measurements {
    samples: Vec<f32>,
    totals: std::collections::BTreeMap<bool, f64>,
    notes: std::collections::BTreeMap<String, String>,
}
#[tauri::command]
fn measurements() -> Measurements {
    Measurements {
        samples: vec![1.5, f32::NEG_INFINITY],
        totals: [(false, f64::NAN), (true, 2.5)].into(),
        notes: Default::default(),
    }
}
mod delivery {
    pub use tauri::ipc::{Channel as Sender, JavaScriptChannelId as Client};
}
use delivery::{Client as EventId, Sender as Stream};

#[derive(serde::Deserialize)]
struct Watch {
    output: EventId,
}

#[tauri::command]
fn stream_nested(webview: tauri::Webview, watch: Watch) -> Result<(), String> {
    let channel = watch.output.channel_on(webview);
    channel.send("ready").map_err(|e| e.to_string())
}

#[tauri::command]
fn stream_maps(
    output: Stream<Option<std::collections::BTreeMap<bool, f64>>>,
) -> Result<(), String> {
    for value in [
        Some(Default::default()),
        None,
        Some([(true, f64::NAN), (false, 1.5)].into()),
    ] {
        output.send(value).map_err(|e| e.to_string())?;
    }
    Ok(())
}
#[tauri::command]
fn reject_counts(present: bool) -> Result<(), Option<std::collections::HashMap<String, usize>>> {
    Err(optional_counts(present))
}
mod handles {
    pub use tauri::{AppHandle as Application, State as Data, Webview, WebviewWindow, Window};
}
use handles::{
    Application as Shell, Data as Managed, Webview as Page, WebviewWindow as Frame, Window as Host,
};

struct Session(&'static str);

#[derive(serde::Deserialize)]
struct Window {
    caption: String,
}

#[tauri::command]
fn inspect_window(
    _app: Shell,
    owner: Host,
    page: Page,
    frame: Frame,
    session: Managed<'_, Session>,
    input: Window,
) -> Vec<String> {
    vec![
        owner.label().into(),
        page.label().into(),
        frame.label().into(),
        session.0.into(),
        input.caption,
    ]
}

mod edit {
    #[tauri::command(rename = "editor.lookup")]
    pub fn lookup_item(text: String) -> String {
        format!("editor:{text}")
    }
}
mod view {
    #[tauri::command(rename = "viewer.lookup")]
    #[allow(non_snake_case)]
    pub async fn lookupItem(index: u8) -> String {
        format!("viewer:{index}")
    }
}
#[tauri::command]
fn lookup_item2() -> String {
    "numbered".into()
}
#[tauri::command]
fn on_desktop() -> String {
    "desktop".into()
}
#[tauri::command]
fn on_mobile() -> String {
    "mobile".into()
}
#[tauri::command]
fn on_windows() -> String {
    "windows".into()
}
#[tauri::command]
fn on_apple() -> String {
    "apple".into()
}
#[tauri::command]
fn on_linux() -> String {
    "linux".into()
}
#[tauri::command]
fn not_registered() -> String {
    "helper".into()
}
mod protocol {
    use super::{delivery, handles};
    pub type Body<'a> = tauri::ipc::Request<'a>;
    pub type Binary = tauri::ipc::Response;
    pub type Notice = delivery::Sender<String>;
    pub type ReplyTo = delivery::Client;
    pub type Owner = handles::Window;
}
use protocol::{Binary as Payload, Body as Input, Notice as Progress};
type CommandInput<'a> = Input<'a>;
type WindowInput = Window;

#[tauri::command]
fn via_request(body: CommandInput<'_>) -> Result<Payload, String> {
    Ok(raw_reply(body))
}
#[tauri::command]
fn via_channel(owner: protocol::Owner, output: Progress) -> Result<(), String> {
    output.send(owner.label().into()).map_err(|e| e.to_string())
}

#[derive(serde::Deserialize)]
struct Listener {
    id: protocol::ReplyTo,
}

#[tauri::command]
fn via_listener(
    webview: tauri::Webview,
    listener: Listener,
    input: WindowInput,
) -> Result<(), String> {
    listener
        .id
        .channel_on(webview)
        .send(input.caption)
        .map_err(|e| e.to_string())
}

#[tauri::command(rename = "choose")]
fn declared_first(number: u32) -> String {
    format!("number:{number}")
}
#[tauri::command(rename = "choose")]
fn registered_first(text: String) -> String {
    format!("text:{text}")
}

#[tauri::command(rename = "route")]
fn default_route(code: u8) -> String {
    format!("other:{code}")
}
#[tauri::command(rename = "route")]
async fn desktop_route() -> String {
    "desktop".into()
}

#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0);
}
#[cfg(mobile)]
#[tauri::command]
async fn client_label(number: u32) -> String {
    format!("mobile:{number}")
}
#[cfg(desktop)]
#[tauri::command]
fn client_label(alias: String) -> String {
    format!("desktop:{alias}")
}

#[cfg(mobile)]
fn main() {
    tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![client_label, on_mobile, finish])
        .run(tauri::generate_context!())
        .expect("test window");
}

#[cfg(desktop)]
fn main() {
    tauri::Builder::default()
        .manage(Session("desktop"))
        .invoke_handler(tauri::generate_handler![
            open_record,
            save_item,
            echo_preferences,
            echo_display,
            echo_filter,
            echo_profiles,
            echo_theme,
            echo_layout,
            echo_palette,
            echo_rgba,
            echo_route,
            echo_pair,
            echo_layers,
            echo_document,
            echo_display_name,
            echo_map_point,
            echo_marker,
            echo_empty_tuple,
            echo_snapshot,
            echo_canvas_edit,
            echo_action,
            echo_reply,
            echo_display_action,
            echo_strict_reply,
            echo_input,
            echo_search,
            echo_fallback,
            echo_content,
            echo_source,
            echo_direction,
            echo_build_data,
            echo_metadata,
            echo_service_mode,
            echo_document_action,
            echo_labels,
            echo_directive,
            echo_score,
            echo_preview,
            #[cfg(feature="labels")]
            echo_label,
            #[cfg(feature="history")]
            echo_future,
            echo_conditional_page,
            echo_glyph,
            echo_letters,
            echo_letter,
            echo_glyph_map,
            echo_plain_order,
            echo_checked_order,
            echo_map_order,
            echo_json_order,
            echo_counted,
            echo_named,
            echo_row_list,
            echo_row_pair,
            echo_nested_row,
            echo_ticket,
            echo_bucket,
            echo_bucket_signed,
            echo_versioned,
            echo_color,
            echo_colors,
            echo_steps,
            echo_limits,
            echo_span,
            echo_epoch,
            echo_char_steps,
            echo_changes,
            echo_rows,
            echo_fixed_bytes,
            echo_fallible,
            echo_outcome,
            echo_fault_code,
            echo_many,
            echo_tree,
            echo_left_phase,
            echo_right_phase,
            echo_left_code,
            echo_right_code,
            echo_left_row,
            echo_right_row,
            echo_view_spec,
            echo_wide,
            window_request,
            echo_window_config,
            echo_effects,
            icon_input,
            read_icon,
            echo_config,
            echo_app_config,
            echo_build_config,
            echo_bundle_config,
            echo_security_config,
            echo_plugin_config,
            read_security,
            read_config,
            current_screen,
            primary_screen,
            screen_at,
            screens,
            selection,
            echo_view,
            echo_record,
            list_bytes,
            echo_packet,
            optional_bytes,
            echo_parts,
            echo_counts,
            echo_sizes,
            inspect_request,
            raw_reply,
            inspect_mixed,
            ping,
            optional,
            reject_value,
            reject_async,
            ratio,
            readings,
            counts,
            optional_counts,
            flags,
            echo_switches,
            echo_codes,
            echo_ports,
            measurements,
            stream_maps,
            stream_nested,
            reject_counts,
            inspect_window,
            edit::lookup_item,
            view::lookupItem,
            lookup_item2,
            #[cfg(desktop)]
            on_desktop,
            #[cfg(mobile)]
            on_mobile,
            #[cfg(windows)]
            on_windows,
            #[cfg(any(target_os = "macos", target_os = "ios"))]
            on_apple,
            #[cfg(unix)]
            #[cfg(target_os = "linux")]
            on_linux,
            via_request,
            via_channel,
            via_listener,
            registered_first,
            declared_first,
            #[cfg(desktop)]
            desktop_route,
            default_route,
            client_label,
            finish
        ])
        .run(tauri::generate_context!())
        .expect("test window");
}
