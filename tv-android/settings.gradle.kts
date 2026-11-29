// Movie Night for Android TV: a native app of its own (docs/tv-design.md),
// built apart from the Expo phone app in ../mobile.
pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositories {
        google()
        mavenCentral()
    }
}

rootProject.name = "movienight-tv"
include(":app")
