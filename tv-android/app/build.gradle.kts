// Movie Night for Android TV (docs/tv-design.md): Jetpack Compose for TV
// (androidx.tv Material) for the screens, Media3 ExoPlayer for playback, the
// same Movie Night API as the phone app.
plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.android)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
}

// The package and the version code are inputs, not guesses: which package
// the TV app ships as on Google Play is the owner's call (docs/tv-design.md,
// "Google Play and the package name"). Test builds use the defaults.
val tvApplicationId = (findProperty("tvApplicationId") as String?) ?: "com.example.movienight"
val tvVersionCode = (findProperty("tvVersionCode") as String?)?.toInt() ?: 1

android {
    namespace = "com.example.movienight.tv"
    compileSdk = 36

    defaultConfig {
        applicationId = tvApplicationId
        minSdk = 26
        targetSdk = 36
        versionCode = tvVersionCode
        versionName = "2.1.5"
        // Test builds (-Pe2e=true) take movienight://e2e-signin, which the
        // emulator walkthroughs sign in with; release builds never do.
        buildConfigField("boolean", "E2E", ((findProperty("e2e") as String?) == "true").toString())
    }

    signingConfigs {
        // A release signed with a real key only when one is handed in (the
        // EAS keystore, through these environment variables); otherwise the
        // debug key, which is what the emulator walkthroughs install.
        create("release") {
            val store = System.getenv("MN_TV_KEYSTORE")
            if (store != null) {
                storeFile = file(store)
                storePassword = System.getenv("MN_TV_KEYSTORE_PASSWORD")
                keyAlias = System.getenv("MN_TV_KEY_ALIAS")
                keyPassword = System.getenv("MN_TV_KEY_PASSWORD")
            } else {
                initWith(getByName("debug"))
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.getByName("release")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }
}

kotlin {
    compilerOptions {
        jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17)
    }
}

dependencies {
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(platform(libs.compose.bom))
    implementation(libs.compose.ui)
    implementation(libs.compose.foundation)
    implementation(libs.tv.material)
    implementation(libs.media3.exoplayer)
    implementation(libs.media3.exoplayer.hls)
    implementation(libs.media3.ui)
    implementation(libs.media3.session)
    implementation(libs.media3.datasource.okhttp)
    implementation(libs.okhttp)
    implementation(libs.kotlinx.serialization.json)
    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.coil.compose)
    implementation(libs.coil.network.okhttp)
    implementation(libs.zxing.core)
    testImplementation(libs.junit)
}
