// Adapted from tauri-cli 2.12.6 templates/mobile/android/app/build.gradle.kts
plugins { id("com.android.application") version "8.10.1"; id("org.jetbrains.kotlin.android") version "2.1.21" }
android {
    buildFeatures { buildConfig = true }
    sourceSets["main"].java.srcDir("build/generated/wry")
    namespace = "org.example.probe"
    compileSdk = 35
    defaultConfig { minSdk = 24; targetSdk = 35; versionCode = 1; versionName = "1.0" }
}
// The folder of the library is embedded into the port as it is, so nothing is built in it.
project(":tauri-android") { layout.buildDirectory = rootProject.layout.buildDirectory.dir("tauri-android") }
dependencies {
    implementation(project(":tauri-android"))
    implementation("androidx.webkit:webkit:1.14.0")
    implementation("androidx.appcompat:appcompat:1.7.1")
    implementation("androidx.activity:activity-ktx:1.10.1")
    implementation("androidx.lifecycle:lifecycle-process:2.8.7")
}
kotlin { compilerOptions { jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_1_8) } }
