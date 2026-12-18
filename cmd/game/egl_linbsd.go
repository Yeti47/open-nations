//go:build (linux && !android) || freebsd || netbsd || openbsd

package main

import "os"

// Work around an ebiten EGL crash under Wayland sessions.
//
// Ebiten's GLFW backend always opens an X11 window (XWayland under a Wayland
// session). For its OpenGL ES context it prefers GLX, but it decides that by
// running the external `glxinfo` (isGLXExtensionForGL2Available in
// internal/ui/ui_linbsd.go); when that binary is missing (mesa-utils not
// installed) it falls back to EGL. The EGL path calls
// eglGetDisplay(X11 Display*), which lets Mesa choose the platform from
// EGL_PLATFORM. Processes started from a native-Wayland Electron app (VS Code
// on Hyprland, for instance) inherit EGL_PLATFORM=wayland, so Mesa reads the
// X11 Display* as a wl_display and segfaults in eglInitialize (addr=0x143,
// the same crash as hajimehoshi/ebiten#3152, which was closed by preferring
// GLX rather than by fixing the EGL path). Still unfixed in ebiten v2.10.6
// and v2.11.0-alpha; the proper fix is eglGetPlatformDisplay with
// EGL_PLATFORM_X11_KHR. Remove this once upstream does that.
//
// Any value but x11 is wrong for this backend, so force it. This relies on
// cgo: with CGO_ENABLED=0 os.Setenv does not reach the C environment and the
// crash returns, so keep cgo enabled for Linux builds.
func init() {
	os.Setenv("EGL_PLATFORM", "x11")
}
