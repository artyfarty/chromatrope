plugins {
	// Kotlin support is built into the Android plugin from AGP 9; adding the separate Kotlin plugin
	// is now an error rather than a redundancy.
	id("com.android.application")
}

android {
	namespace = "io.chromatrope.tv"
	compileSdk = 36

	defaultConfig {
		applicationId = "io.chromatrope.tv"
		// The primary device runs Android 11; Google TV hardware is newer. Nothing here needs
		// anything recent, so the floor is set by what is worth testing on rather than by the code.
		minSdk = 23
		targetSdk = 36
		versionCode = 1
		versionName = "0.1"
	}

	buildTypes {
		debug {
			// Installs beside anything else, so a test build can never disturb a screensaver
			// somebody is actually using.
			applicationIdSuffix = ".debug"
		}
		release {
			isMinifyEnabled = false
		}
	}

	compileOptions {
		sourceCompatibility = JavaVersion.VERSION_17
		targetCompatibility = JavaVersion.VERSION_17
	}
}

// No dependencies on purpose. A DreamService hosting a WebView needs nothing from AndroidX, and an
// empty dependency list is one fewer thing to keep current on a device that runs unattended.
dependencies {}
