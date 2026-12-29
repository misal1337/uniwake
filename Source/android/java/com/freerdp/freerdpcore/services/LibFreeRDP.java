/*
   Android FreeRDP JNI Wrapper, cut down for Uniwake.

   Copyright 2013 Thincast Technologies GmbH, Author: Martin Fleisz

   This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
   If a copy of the MPL was not distributed with this file, You can obtain one at
   http://mozilla.org/MPL/2.0/.
*/

package com.freerdp.freerdpcore.services;

import android.content.Context;
import android.graphics.Bitmap;

// The native library calls the private static methods below by name, from its own threads. Uniwake
// shows one session at a time, but an old one may still be closing when the next one opens, so every
// call goes to the listener of its own instance.
public class LibFreeRDP {
    public interface Listener {
        void onConnected();
        void onEnded(boolean clean, String errorName, String errorText); // exactly once per connect()
        void onReconnecting();
        void onDesktopSize(int width, int height);
        void onPaint(int x, int y, int width, int height);
        boolean onAuthenticate(StringBuilder user, StringBuilder domain, StringBuilder password);
        int onCertificate(String host, String pem, String fingerprint, String subject, boolean otherName, boolean changed);
        void onClipboard(String text);
        void onPointer(int[] pixels, int width, int height, int hotX, int hotY); // null pixels: hidden
        void onPointerDefault();
    }

    private static final java.util.Map<Long, Listener> listeners = new java.util.concurrent.ConcurrentHashMap<>();
    private static final java.util.Set<Long> running = new java.util.HashSet<>();

    static {
        System.loadLibrary("uniwake-rdp");
        uniwake_init();
    }

    private static native void uniwake_init();
    private static native boolean uniwake_set_display(long inst, int width, int height, int desktopScale, int deviceScale);
    private static native boolean uniwake_send_clipboard(long inst, byte[] utf8);
    private static native boolean uniwake_clipboard_ready(long inst);
    private static native boolean uniwake_prefer_pem(long inst);
    private static native String uniwake_error_name(long inst);
    private static native String freerdp_get_version();
    private static native long freerdp_new(Context context);
    private static native void freerdp_free(long inst);
    private static native boolean freerdp_parse_arguments(long inst, String[] args);
    private static native boolean freerdp_connect(long inst);
    private static native boolean freerdp_disconnect(long inst);
    private static native void freerdp_set_foreground(long inst, boolean foreground);
    private static native boolean freerdp_update_graphics(long inst, Bitmap bitmap, int x, int y, int width, int height);
    private static native boolean freerdp_send_cursor_event(long inst, int x, int y, int flags);
    private static native boolean freerdp_send_key_event(long inst, int keycode, boolean down);
    private static native boolean freerdp_send_unicodekey_event(long inst, int keycode, boolean down);
    private static native boolean freerdp_is_unicode_input_supported(long inst);
    private static native String freerdp_get_last_error_string(long inst);

    public static String version() { return freerdp_get_version(); }

    // Prepares a session; 0 when the library refuses it. Afterwards connect() starts it, and end() must
    // be called in any case.
    public static long create(Context context, String[] args, Listener l) {
        long inst = freerdp_new(context.getApplicationContext());
        if (inst == 0) return 0;
        if (!freerdp_parse_arguments(inst, args)) {
            freerdp_free(inst);
            return 0;
        }
        uniwake_prefer_pem(inst);
        listeners.put(inst, l);
        return inst;
    }

    public static boolean connect(long inst) {
        synchronized (running) { running.add(inst); }
        if (freerdp_connect(inst)) return true;
        ended(inst);
        return false;
    }

    // Disconnects if needed, waits for the session's thread and frees it. Not for the UI thread.
    public static void end(long inst) {
        synchronized (running) {
            if (running.contains(inst)) freerdp_disconnect(inst);
            while (running.contains(inst)) {
                try { running.wait(); } catch (InterruptedException ignored) { }
            }
        }
        listeners.remove(inst);
        freerdp_free(inst);
    }

    private static void ended(long inst) {
        synchronized (running) {
            running.remove(inst);
            running.notifyAll();
        }
    }

    public static void foreground(long inst, boolean on) { freerdp_set_foreground(inst, on); }
    public static boolean copyPixels(long inst, Bitmap b, int x, int y, int w, int h) { return freerdp_update_graphics(inst, b, x, y, w, h); }
    public static void mouse(long inst, int x, int y, int flags) { freerdp_send_cursor_event(inst, x, y, flags); }
    public static void key(long inst, int vk, boolean down) { freerdp_send_key_event(inst, vk, down); }
    public static boolean takesUnicode(long inst) { return freerdp_is_unicode_input_supported(inst); }
    public static void unicode(long inst, char c, boolean down) { freerdp_send_unicodekey_event(inst, c, down); }
    public static boolean display(long inst, int w, int h, int scale, int deviceScale) { return uniwake_set_display(inst, w, h, scale, deviceScale); }
    public static boolean clipboardReady(long inst) { return uniwake_clipboard_ready(inst); }
    public static boolean clipboard(long inst, String text) { return uniwake_send_clipboard(inst, text.getBytes(java.nio.charset.StandardCharsets.UTF_8)); }

    // ---- called by the library ----

    private static void OnPreConnect(long inst) { }
    private static void OnConnectionSuccess(long inst) {
        Listener l = listeners.get(inst);
        if (l != null) l.onConnected();
    }
    private static void finish(long inst, boolean clean) {
        Listener l = listeners.get(inst);
        String name = uniwake_error_name(inst), text = freerdp_get_last_error_string(inst);
        if (l != null) l.onEnded(clean, name, text);
        ended(inst);
    }
    private static void OnConnectionFailure(long inst) { finish(inst, false); }
    private static void OnDisconnecting(long inst) { }
    private static void OnDisconnected(long inst) { finish(inst, true); }
    private static void OnReconnecting(long inst) {
        Listener l = listeners.get(inst);
        if (l != null) l.onReconnecting();
    }
    private static void OnSettingsChanged(long inst, int width, int height, int bpp) {
        Listener l = listeners.get(inst);
        if (l != null) l.onDesktopSize(width, height);
    }
    private static void OnGraphicsResize(long inst, int width, int height, int bpp) { OnSettingsChanged(inst, width, height, bpp); }
    private static void OnGraphicsUpdate(long inst, int x, int y, int width, int height) {
        Listener l = listeners.get(inst);
        if (l != null) l.onPaint(x, y, width, height);
    }
    private static boolean OnAuthenticate(long inst, StringBuilder user, StringBuilder domain, StringBuilder password) {
        Listener l = listeners.get(inst);
        return l != null && l.onAuthenticate(user, domain, password);
    }
    private static boolean OnGatewayAuthenticate(long inst, StringBuilder user, StringBuilder domain, StringBuilder password) { return false; }
    // The flags are RDP_VERIFY_CERT_FLAG in freerdp.h: 0x80 the name does not match, 0x200 PEM.
    private static int certificate(Listener l, String host, String subject, String fp, long flags, boolean changed) {
        boolean pem = (flags & 0x200) != 0;
        return l.onCertificate(host, pem ? fp : null, pem ? null : fp, subject, (flags & 0x80) != 0, changed);
    }
    private static int OnVerifyCertificateEx(long inst, String host, long port, String commonName, String subject, String issuer, String fingerprint, long flags) {
        Listener l = listeners.get(inst);
        return l == null ? 0 : certificate(l, host, subject, fingerprint, flags, false);
    }
    private static int OnVerifyChangedCertificateEx(long inst, String host, long port, String commonName, String subject, String issuer, String fingerprint, String oldSubject, String oldIssuer, String oldFingerprint, long flags) {
        Listener l = listeners.get(inst);
        return l == null ? 0 : certificate(l, host, subject, fingerprint, flags, true);
    }
    private static boolean OnExperimentalFeature(long inst, int feature) { return false; }
    private static void OnRemoteClipboardChanged(long inst, String data) {
        Listener l = listeners.get(inst);
        if (l != null && data != null) l.onClipboard(data);
    }
    private static void OnRemoteClipboardHtmlChanged(long inst, String text, String html) { OnRemoteClipboardChanged(inst, text); }
    private static void OnRemoteClipboardImageChanged(long inst, byte[] data) { }
    private static void OnPointerSet(long inst, int[] pixels, int width, int height, int hotX, int hotY) {
        Listener l = listeners.get(inst);
        if (l != null) l.onPointer(pixels, width, height, hotX, hotY);
    }
    private static void OnPointerSetNull(long inst) {
        Listener l = listeners.get(inst);
        if (l != null) l.onPointer(null, 0, 0, 0, 0);
    }
    private static void OnPointerSetDefault(long inst) {
        Listener l = listeners.get(inst);
        if (l != null) l.onPointerDefault();
    }
    private static void OnRailWindowUpdate(long inst, long windowId, int width, int height, int[] pixels) { }
}
