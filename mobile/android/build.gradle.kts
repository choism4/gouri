// Adapted from tauri-cli 2.12.6 templates/mobile/android/app/build.gradle.kts
plugins { id("com.android.application") version "8.10.1"; id("org.jetbrains.kotlin.android") version "2.1.21" }
android {
    namespace = "org.example.probe"
    compileSdk = 35
    defaultConfig { minSdk = 24; targetSdk = 35; versionCode = 1; versionName = "1.0" }
}
dependencies { implementation("androidx.webkit:webkit:1.14.0") }
kotlin { compilerOptions { jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_1_8) } }
