package com.github.misal1337.uniwake;

// Uniwake for Android: a full-screen WebView showing the app's own page, served by the app's core
// (the same Go program as on the desktop, shipped as lib/<abi>/libuniwake.so and started from the
// app's native library folder). See Source/android_app.go for the core's side of the handshake.

import android.app.Activity;
import android.app.PendingIntent;
import android.app.UiModeManager;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageInstaller;
import android.content.res.Configuration;
import android.graphics.Color;
import android.net.ConnectivityManager;
import android.net.LinkProperties;
import android.net.Network;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.Base64;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.inputmethod.InputMethodManager;
import android.webkit.JavascriptInterface;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import android.widget.TextView;
import android.window.OnBackInvokedDispatcher;

import java.io.BufferedReader;
import java.io.File;
import java.io.FileInputStream;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.net.InetAddress;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.security.SecureRandom;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.TimeZone;

import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

import org.json.JSONObject;

public class MainActivity extends Activity {
    private FrameLayout root;
    private WebView web;
    private Process core;
    private OutputStream coreIn;
    private String base;
    private final Handler ui = new Handler(Looper.getMainLooper());

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().setDecorFitsSystemWindows(false);

        root = new FrameLayout(this);
        // Keep the page clear of the status bar, navigation bar, camera cut-out and keyboard; the
        // page's own background shows behind the bars.
        root.setOnApplyWindowInsetsListener((v, insets) -> {
            android.graphics.Insets i = insets.getInsets(WindowInsets.Type.systemBars()
                    | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
            v.setPadding(i.left, i.top, i.right, i.bottom);
            return WindowInsets.CONSUMED;
        });

        web = new WebView(this);
        WebSettings ws = web.getSettings();
        ws.setJavaScriptEnabled(true);
        ws.setDomStorageEnabled(true);
        ws.setAllowFileAccess(false);
        ws.setAllowContentAccess(false);
        ws.setSupportZoom(false);
        ws.setBuiltInZoomControls(false);
        ws.setMediaPlaybackRequiresUserGesture(true);
        web.setBackgroundColor(Color.TRANSPARENT);
        web.setOverScrollMode(View.OVER_SCROLL_NEVER);
        web.setFocusable(true);
        web.setFocusableInTouchMode(true);
        web.addJavascriptInterface(new Bridge(), "UniwakeAndroid");
        web.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest req) {
                String u = req.getUrl().toString();
                if (base != null && u.startsWith(base)) return false;
                openLink(u); // anything else (unifi.ui.com, GitHub) opens in the browser
                return true;
            }
        });
        root.addView(web, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        setContentView(root);
        applyBars(isNight());

        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::back);
        }
        File[] old = new File(getCacheDir(), "update").listFiles(); // an installed or abandoned update
        if (old != null) for (File f : old) f.delete();
        startCore();
    }

    @SuppressWarnings("deprecation")
    @Override
    public void onBackPressed() { back(); } // Android 12 (13+ uses the callback above)

    // Back closes the page's open menu or dialog first; with none open it leaves the app.
    private void back() {
        if (base == null) { finish(); return; }
        web.evaluateJavascript("window.__back ? window.__back() : false", r -> {
            if (!"true".equals(r)) finish();
        });
    }

    @Override
    protected void onDestroy() {
        if (core != null) core.destroy();
        web.destroy();
        super.onDestroy();
    }

    @Override
    public void onConfigurationChanged(Configuration c) {
        super.onConfigurationChanged(c);
        web.evaluateJavascript("window.__sys && window.__sys()", null); // dark mode may have changed
    }

    private boolean isNight() {
        return (getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES;
    }

    private boolean isTv() {
        UiModeManager m = (UiModeManager) getSystemService(Context.UI_MODE_SERVICE);
        return m != null && m.getCurrentModeType() == Configuration.UI_MODE_TYPE_TELEVISION;
    }

    private void applyBars(boolean dark) {
        WindowInsetsController c = getWindow().getInsetsController();
        if (c == null) return;
        int light = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
        c.setSystemBarsAppearance(dark ? 0 : light, light);
    }

    private void openLink(String u) {
        try {
            startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(u)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
        } catch (Exception e) {
            // no browser (some TVs): nothing to open it with
        }
    }

    // Remote Desktop is for phones and tablets, where the library is shipped (arm64); never on a TV.
    private boolean hasRdp() {
        return !isTv() && !getPackageManager().hasSystemFeature("android.software.leanback")
                && new File(getApplicationInfo().nativeLibraryDir, "libuniwake-rdp.so").isFile();
    }

    private void openRdp(String json) {
        if (!hasRdp()) return;
        try {
            RdpActivity.open(this, json);
        } catch (Exception e) {
            showError("Remote Desktop couldn't open: " + e);
        }
    }

    // ---- the core ----

    private void startCore() {
        try {
            File exe = new File(getApplicationInfo().nativeLibraryDir, "libuniwake.so");
            ProcessBuilder pb = new ProcessBuilder(exe.getAbsolutePath(), "android");
            Map<String, String> env = pb.environment();
            env.put("UNIWAKE_CONFIG_DIR", new File(getFilesDir(), "config").getAbsolutePath());
            env.put("UNIWAKE_CACHE_DIR", getCacheDir().getAbsolutePath());
            env.put("UNIWAKE_DNS", dnsServers());
            env.put("UNIWAKE_RDP", hasRdp() ? "1" : "0");
            env.put("TZ", TimeZone.getDefault().getID());
            env.put("HOME", getFilesDir().getAbsolutePath());
            env.put("UNIWAKE_ACCENT_LIGHT", hex(getColor(android.R.color.system_accent1_600)));
            env.put("UNIWAKE_ACCENT_DARK", hex(getColor(android.R.color.system_accent1_200)));
            pb.redirectErrorStream(false);
            core = pb.start();
            coreIn = core.getOutputStream();
            coreIn.write((masterKeyHex() + "\n").getBytes(StandardCharsets.US_ASCII));
            coreOut = coreIn;
            coreIn.flush(); // stdin stays open: the core quits when this process goes away
            Thread t = new Thread(this::readCore, "uniwake-core");
            t.setDaemon(true);
            t.start();
        } catch (Exception e) {
            showError("Uniwake couldn't start: " + e);
        }
    }

    // Sends the core a line, from any screen of the app.
    private static volatile OutputStream coreOut;

    static void tellCore(String line) {
        OutputStream o = coreOut;
        if (o == null) return;
        new Thread(() -> {
            try {
                synchronized (o) {
                    o.write((line + "\n").getBytes(StandardCharsets.UTF_8));
                    o.flush();
                }
            } catch (Exception ignored) { // the core is gone
            }
        }).start();
    }

    private void readCore() {
        try (BufferedReader r = new BufferedReader(new InputStreamReader(core.getInputStream(), StandardCharsets.UTF_8))) {
            String line;
            while ((line = r.readLine()) != null) {
                int tab = line.indexOf('\t');
                if (tab < 0) continue;
                String kind = line.substring(0, tab), v = line.substring(tab + 1);
                if (kind.equals("url")) {
                    ui.post(() -> {
                        base = v;
                        web.loadUrl(v);
                        web.requestFocus();
                    });
                } else if (kind.equals("open") && v.startsWith("https://")) {
                    ui.post(() -> openLink(v));
                } else if (kind.equals("install")) {
                    ui.post(() -> installUpdate(v));
                } else if (kind.equals("rdp")) {
                    ui.post(() -> openRdp(v));
                }
            }
        } catch (Exception ignored) {
        }
        if (!isFinishing()) {
            String err = "";
            try (BufferedReader r = new BufferedReader(new InputStreamReader(core.getErrorStream(), StandardCharsets.UTF_8))) {
                String l;
                while ((l = r.readLine()) != null) err += l + "\n";
            } catch (Exception ignored) {
            }
            final String msg = "Uniwake's core stopped.\n\n" + err;
            ui.post(() -> showError(msg));
        }
    }

    private void showError(String msg) {
        TextView tv = new TextView(this);
        tv.setText(msg);
        tv.setTextIsSelectable(true);
        tv.setGravity(Gravity.CENTER);
        tv.setPadding(48, 48, 48, 48);
        root.removeAllViews();
        root.addView(tv);
    }

    private String dnsServers() {
        List<String> out = new ArrayList<>();
        try {
            ConnectivityManager cm = getSystemService(ConnectivityManager.class);
            Network n = cm.getActiveNetwork();
            LinkProperties lp = n == null ? null : cm.getLinkProperties(n);
            if (lp != null) for (InetAddress a : lp.getDnsServers()) out.add(a.getHostAddress());
        } catch (Exception ignored) {
        }
        return String.join(",", out);
    }

    private static String hex(int argb) {
        return String.format("#%06x", argb & 0xFFFFFF);
    }

    // A random 32-byte key for the core, kept encrypted by a non-exportable Android Keystore key.
    // The core seals the UniFi API key with it.
    private String masterKeyHex() throws Exception {
        KeyStore ks = KeyStore.getInstance("AndroidKeyStore");
        ks.load(null);
        String alias = "uniwake-master";
        if (!ks.containsAlias(alias)) {
            KeyGenerator g = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
            g.init(new KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .setKeySize(256)
                    .build());
            g.generateKey();
        }
        SecretKey k = (SecretKey) ks.getKey(alias, null);
        SharedPreferences p = getSharedPreferences("core", MODE_PRIVATE);
        String saved = p.getString("dk", null);
        byte[] dk = null;
        if (saved != null) {
            try {
                byte[] b = Base64.decode(saved, Base64.NO_WRAP);
                Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
                c.init(Cipher.DECRYPT_MODE, k, new GCMParameterSpec(128, b, 0, 12));
                dk = c.doFinal(b, 12, b.length - 12);
            } catch (Exception e) {
                dk = null; // the Keystore key changed: the saved API key must be entered again
            }
        }
        if (dk == null) {
            dk = new byte[32];
            new SecureRandom().nextBytes(dk);
            Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
            c.init(Cipher.ENCRYPT_MODE, k);
            byte[] iv = c.getIV(), ct = c.doFinal(dk);
            byte[] b = new byte[iv.length + ct.length];
            System.arraycopy(iv, 0, b, 0, iv.length);
            System.arraycopy(ct, 0, b, iv.length, ct.length);
            p.edit().putString("dk", Base64.encodeToString(b, Base64.NO_WRAP)).commit();
        }
        StringBuilder sb = new StringBuilder();
        for (byte x : dk) sb.append(String.format("%02x", x));
        return sb.toString();
    }

    // ---- updates ----
    // The core downloads the release's APK into the cache and checks it against GitHub's SHA-256
    // digest; this installs it. Android needs the user's permission for Uniwake to install apps:
    // asked once, then kept. The first update also shows Android's own confirmation (the APK was
    // installed by another app); after that Uniwake is the installer, so updates need no tap.

    private static final String ACTION_INSTALL_STATUS = "com.github.misal1337.uniwake.INSTALL_STATUS";
    private String pendingApk;          // waiting for the install permission
    private boolean askedInstallPermission;

    private void tellPage(String status, String msg) {
        web.evaluateJavascript("window.__updStatus && window.__updStatus(" + JSONObject.quote(status) + "," + JSONObject.quote(msg) + ")", null);
    }

    private void installUpdate(String path) {
        File apk = new File(path);
        File dir = new File(getCacheDir(), "update");
        if (!apk.isFile() || !dir.equals(apk.getParentFile())) {
            tellPage("error", "The downloaded update is missing. Try again.");
            return;
        }
        if (!getPackageManager().canRequestPackageInstalls()) {
            pendingApk = path;
            askedInstallPermission = true;
            tellPage("permission", "");
            try {
                startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + getPackageName())));
            } catch (Exception e) {
                try {
                    startActivity(new Intent(Settings.ACTION_SECURITY_SETTINGS));
                } catch (Exception e2) {
                    askedInstallPermission = false;
                    tellPage("error", "Open Settings, then Apps → Uniwake (or Security → Unknown sources) and allow it to install apps. Then check for updates again.");
                }
            }
            return;
        }
        PackageInstaller pi = getPackageManager().getPackageInstaller();
        PackageInstaller.SessionParams sp = new PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL);
        sp.setAppPackageName(getPackageName());
        sp.setSize(apk.length());
        sp.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED);
        int id = -1;
        try {
            id = pi.createSession(sp);
            try (PackageInstaller.Session s = pi.openSession(id)) {
                try (InputStream in = new FileInputStream(apk); OutputStream out = s.openWrite("base.apk", 0, apk.length())) {
                    byte[] buf = new byte[1 << 16];
                    int n;
                    while ((n = in.read(buf)) > 0) out.write(buf, 0, n);
                    s.fsync(out);
                }
                Intent cb = new Intent(this, MainActivity.class).setAction(ACTION_INSTALL_STATUS);
                PendingIntent p = PendingIntent.getActivity(this, id, cb, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_MUTABLE);
                s.commit(p.getIntentSender());
            }
            tellPage("installing", "");
        } catch (Exception e) {
            if (id >= 0) try { pi.abandonSession(id); } catch (Exception ignored) { }
            tellPage("error", "Android couldn't start the update: " + e.getMessage());
        }
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (!askedInstallPermission) return; // back from the "install unknown apps" setting
        askedInstallPermission = false;
        String apk = pendingApk;
        pendingApk = null;
        if (apk == null) return;
        if (getPackageManager().canRequestPackageInstalls()) installUpdate(apk);
        else tellPage("error", "Uniwake wasn't allowed to install apps, so the update wasn't installed. Android asks for this only to install Uniwake's own updates.");
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        if (!ACTION_INSTALL_STATUS.equals(intent.getAction())) return;
        int status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
        if (status == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            @SuppressWarnings("deprecation")
            Intent confirm = intent.getParcelableExtra(Intent.EXTRA_INTENT);
            if (confirm != null) {
                try {
                    startActivity(confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
                    return;
                } catch (Exception ignored) {
                }
            }
            tellPage("error", "Android couldn't show the update's confirmation.");
        } else if (status == PackageInstaller.STATUS_SUCCESS) {
            tellPage("done", ""); // Android normally ends this copy before this arrives
        } else if (status == PackageInstaller.STATUS_FAILURE_ABORTED) {
            tellPage("error", "The update was cancelled.");
        } else {
            String m = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE);
            tellPage("error", "Android didn't install the update" + (m != null ? ": " + m : "."));
        }
    }

    // ---- what the page may ask of the app ----

    private class Bridge {
        @JavascriptInterface
        public boolean isTv() { return MainActivity.this.isTv(); }

        @JavascriptInterface
        public void copy(String text) {
            ui.post(() -> {
                ClipboardManager cm = getSystemService(ClipboardManager.class);
                if (cm != null) cm.setPrimaryClip(ClipData.newPlainText("MAC address", text));
            });
        }

        @JavascriptInterface
        public void theme(boolean dark, String bg) {
            ui.post(() -> {
                applyBars(dark);
                try { root.setBackgroundColor(Color.parseColor(bg)); } catch (Exception ignored) { }
            });
        }

        @JavascriptInterface
        public boolean systemDark() { return isNight(); }

        // TV: text fields open the on-screen keyboard only when the user presses OK on them (the
        // keyboard would otherwise take over the D-pad as soon as the focus passes over a field).
        @JavascriptInterface
        public void showKeyboard() {
            ui.postDelayed(() -> {
                InputMethodManager imm = getSystemService(InputMethodManager.class);
                if (imm != null) imm.showSoftInput(web, 0);
            }, 50);
        }
    }
}
