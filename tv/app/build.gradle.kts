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

	testOptions {
		unitTests {
			// The tests here are about arithmetic, not about Android. Anything of the platform that
			// does wander into one should answer blandly rather than throw.
			isReturnDefaultValues = true
		}
	}
}

// Nothing ships with a dependency.
//
// The native renderer draws with the View system and loads its own bitmaps, which is a deliberate
// choice and not an oversight: this client exists to run on hardware a WebView is too heavy for,
// and an APK that carries a UI toolkit and an image library to draw two ImageViews and a caption is
// pulling in the opposite direction. See docs/adr/0001-rendering-engine.md.
//
// The one exception never reaches a device: the pan arithmetic is the look of the thing and it is
// pure enough to check on a desktop.
dependencies {
	testImplementation("junit:junit:4.13.2")
}
