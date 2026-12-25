pluginManagement { repositories { google(); mavenCentral(); gradlePluginPortal() } }
dependencyResolutionManagement { repositories { google(); mavenCentral() } }
rootProject.name = "probe"
// The library of tauri. Its path plugin is a class that every application starts with.
include(":tauri-android")
project(":tauri-android").projectDir = file("../../internal/port/tauri/mobile/android")
