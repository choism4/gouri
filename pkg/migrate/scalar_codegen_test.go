package migrate

import (
	"path/filepath"
	"testing"
)

func TestImportedScalarBindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
 use serde_json::Number as Amount;
 use std::collections::{BTreeMap as Lookup,BTreeSet as Items};
 use std::primitive::{u128 as Stamp,u16 as Port};
 use std::net::{IpAddr as Address,SocketAddrV6 as Socket};
 use std::ffi::{OsString as Filename,CString as Label};
 use std::path::PathBuf as Target;
 use tauri::Url as Link;
 use uuid::Uuid as Id;
 use chrono::{NaiveDate as Day, naive::NaiveTime as Clock};
 use chrono::{DateTime as When, offset::Utc as Zone, Local as System};
 type Instant=When<chrono::FixedOffset>;
 #[tauri::command] fn moment(input: When<Zone>)->When<Zone> {input}
 #[tauri::command] fn local(input: Vec<When<System>>)->Vec<When<System>> {input}
 #[tauri::command] fn stamp(input: Option<Instant>)->Option<Instant> {input}
 #[tauri::command] fn calendar(input: Vec<Option<Day>>)->Vec<Option<Day>> {input}
 #[tauri::command] fn calendar_time(input: Lookup<Day,Clock>)->Lookup<Day,Clock> {input}
 #[tauri::command] fn meeting(input: chrono::NaiveDateTime)->chrono::NaiveDateTime {input}
 type Identifier=Id;
 type LocalName=Filename;
 type Code=Port;
 type Decimal=Amount;
 #[tauri::command] fn total(input: Amount)->Amount {input}
 #[tauri::command] fn addresses(input: Items<Address>)->Items<Address> {input}
 #[tauri::command] fn hosts(input: Vec<Items<Socket>>)->Vec<Items<Socket>>{input}
 #[tauri::command] fn rows(input: Lookup<Address,Vec<Identifier>>)->Lookup<Address,Vec<Identifier>>{input}
 #[tauri::command] fn locations(input: Lookup<Link,Option<Target>>)->Lookup<Link,Option<Target>>{input}
 #[tauri::command] fn ids(input: Vec<Stamp>)->Vec<Stamp>{input}
 #[tauri::command] fn files(input: Items<LocalName>)->Items<LocalName>{input}
 #[tauri::command] fn label(input: Option<Label>)->Option<Label>{input}
 #[tauri::command] fn bytes(input: Lookup<Label,Vec<u8>>)->Lookup<Label,Vec<u8>>{input}
 #[tauri::command] fn paths(input: Lookup<LocalName,Code>)->Lookup<LocalName,Code>{input}
 #[tauri::command] fn counts(input: std::collections::HashMap<Decimal,Port>)->std::collections::HashMap<Decimal,Port>{input}
 #[tauri::command] fn ports(input: Lookup<Port,Address>)->Lookup<Port,Address>{input}
 `, false)
	want := map[string][2]string{
		"total":         {"json.Number", ""},
		"calendar":      {"[]*string", "NaiveDate"},
		"moment":        {"string", "DateTimeUtc"},
		"local":         {"[]string", "DateTimeLocal"},
		"stamp":         {"*Instant", "DateTimeFixedOffset"},
		"calendar_time": {"map[string]string", "NaiveDate:NaiveTime"},
		"meeting":       {"string", "NaiveDateTime"},
		"addresses":     {"tauricmd.IPSet", "IpAddr"},
		"hosts":         {"[]tauricmd.SocketSet", "SocketAddrV6"},
		"rows":          {"map[string][]Identifier", "IpAddr:UuidBefore120"},
		"locations":     {"map[string]*string", "Url:PathBuf"},
		"ids":           {"[]tauricmd.Uint128", ""},
		"files":         {"tauricmd.ByteStringSet[tauricmd.OSString]", ""},
		"label":         {"*tauricmd.CString", ""},
		"bytes":         {"tauricmd.ByteStringMap[tauricmd.CString,tauricmd.Bytes]", ""},
		"paths":         {"tauricmd.ByteStringMap[tauricmd.OSString,Code]", "u16"},
		"counts":        {"map[json.Number]uint", "u16"},
		"ports":         {"tauricmd.BTreeMap[uint,string]", "u16:IpAddr"},
	}
	for i := range scan.Commands {
		scan.Commands[i].uuidHint = "UuidBefore120"
	}
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	if !plan.useSequenceTypes() || len(plan.commands) != len(want) {
		t.Fatal(len(plan.commands), scan.Warnings)
	}
	for _, cmd := range plan.commands {
		param := cmd.Params[0]
		hint := plan.scalarHint(param.RustType, param.GoType)
		exp := want[cmd.Name]
		if param.GoType != exp[0] || cmd.GoReturn != exp[0] || hint != exp[1] {
			t.Errorf("%s: %s => %s -> %s (%q), want %s (%q)", cmd.Name, param.RustType, param.GoType, cmd.GoReturn, hint, exp[0], exp[1])
		}
	}
}

func TestUUIDVisitorFromLockedMember(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "app")
	writeFile(t, filepath.Join(root, "Cargo.toml"), "[workspace]\nmembers=['app','other']\n")
	writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='editor'\nversion='1.0.0'\n[dependencies]\nids={package='uuid',version='1'}\n")
	writeFile(t, filepath.Join(root, "Cargo.lock"), `version=4
 [[package]]
 name="editor"
 version="1.0.0"
 dependencies=["uuid 1.23.1", "tauri"]
 [[package]]
 name="other"
 version="1.0.0"
 dependencies=["uuid 1.19.0"]
 [[package]]
 name="tauri"
 version="2.12.7"
 dependencies=["uuid 1.30.0", "tauri-utils 2.10.4"]
 [[package]]
 name="tauri-utils"
 version="2.8.1"
 dependencies=["uuid 1.23.1"]
 [[package]]
 name="tauri-utils"
 version="2.10.4"
 dependencies=["uuid 1.19.0"]
 [[package]]
 name="uuid"
 version="1.19.0"
 [[package]]
 name="uuid"
 version="1.23.1"
 [[package]]
 name="uuid"
 version="1.30.0"
 `)
	v := loadCargoMember(root, dir).versions
	if v["uuid"] != "1.23.1" || v["tauri"] != "2.12.7" || v["tauri/tauri-utils/uuid"] != "1.19.0" {
		t.Fatal(v)
	}
	for version, want := range map[string]string{"1.19.0": "UuidBefore120", "1.20.0": "Uuid120", "1.22.0": "Uuid120", "1.23.0": "Uuid1230", "1.23.1": "Uuid1230", "1.23.2": "Uuid1232", "1.26.1": "Uuid1232", "1.27.0": "Uuid", "": "Uuid"} {
		if got := uuidVisitor(version); got != want {
			t.Errorf("%s: %q, want %q", version, got, want)
		}
	}
}

func TestChronoTimestampFieldAdapters(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
 use chrono::{DateTime, Utc, NaiveDateTime};
 use chrono::serde::ts_milliseconds as millis;
 #[derive(serde::Serialize,serde::Deserialize)]
 struct Packet {
   #[serde(with="chrono::serde::ts_seconds")] seconds:DateTime<Utc>,
   #[serde(with="millis")] millis:DateTime<Utc>,
   #[serde(with="chrono::serde::ts_microseconds_option")] micros:Option<DateTime<Utc>>,
   #[serde(default,with="chrono::naive::serde::ts_nanoseconds_option")] nanos:Option<NaiveDateTime>,
   #[serde(serialize_with="millis::serialize",deserialize_with="millis::deserialize")] pair:DateTime<Utc>,
   #[serde(serialize_with="millis::serialize",deserialize_with="custom::deserialize")] mixed:DateTime<Utc>,
   #[serde(serialize_with="millis::serialize")] outgoing:DateTime<Utc>,
   #[serde(with="calendar::ts_seconds")] other:DateTime<Utc>,
   day:chrono::NaiveDate,
 }
 #[tauri::command]fn inspect(value:Packet)->Packet{value}
 `, false)
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	plan.useSequenceTypes()
	if len(plan.structs) != 1 || len(plan.structs[0].Fields) != 9 {
		t.Fatalf("packet: %+v", scan.Warnings)
	}
	for i, want := range []string{"int64/ts_seconds", "int64/ts_milliseconds", "*int64/ts_microseconds", "*int64/naive_ts_nanoseconds", "int64/ts_milliseconds", "string/DateTimeUtc", "string/DateTimeUtc", "string/DateTimeUtc", "string/NaiveDate"} {
		f := plan.structs[0].Fields[i]
		if got := f.GoType + "/" + plan.fieldHint(f); got != want {
			t.Errorf("%s got %s, want %s", f.GoName, got, want)
		}
	}
}
