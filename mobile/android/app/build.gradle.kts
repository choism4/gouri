plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "dev.gouri.android"
    compileSdk = 34

    defaultConfig {
        // Template applicationId; `gouri build --target android` should
        // rewrite this from gouri.conf.json "identifier".
        applicationId = "dev.gouri.android"
        minSdk = 26
        targetSdk = 34
        versionCode = 1
        versionName = "0.1.0"

        // The Go core is a PIE executable named like a shared library
        // (see ../build-go.sh). CGO_ENABLED=0 internal linking only works
        // for android/arm64, so arm64-v8a is the only ABI for now;
        // x86_64 emulators cannot run the core.
        ndk {
            abiFilters += listOf("arm64-v8a")
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            // No signing config in the template: release signing is the
            // app author's keystore, wired up outside this scaffold.
        }
    }

    packaging {
        jniLibs {
            // The core must be extracted to nativeLibraryDir as a real file
            // so the host can exec it. Legacy packaging + extractNativeLibs
            // in the manifest guarantee that; do not remove either without
            // re-verifying exec on a device.
            useLegacyPackaging = true
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
}

dependencies {
    // Deliberately empty: the host uses only android.webkit + stdlib.
    // androidx.webkit (WebViewAssetLoader, document-start scripts) is the
    // first upgrade to consider; see ../README.md.
}
