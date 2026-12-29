package com.github.misal1337.uniwake;

// A Remote Desktop session on its own screen (phones and tablets). The connection is FreeRDP's
// (LibFreeRDP.java, Source/android/freerdp); the details come from Uniwake's core through
// MainActivity, in memory only.

import android.app.Activity;
import android.app.Dialog;
import android.content.ClipData;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.Intent;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.graphics.Rect;
import android.graphics.drawable.GradientDrawable;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.view.inputmethod.InputMethodManager;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.window.OnBackInvokedDispatcher;

import com.freerdp.freerdpcore.services.LibFreeRDP;

import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.SynchronousQueue;

import org.json.JSONObject;

public class RdpActivity extends Activity implements RdpView.Out {
    private static JSONObject next; // the session to open, handed over by open()

    static void open(Context c, String json) throws Exception {
        next = new JSONObject(json);
        c.startActivity(new Intent(c, RdpActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
    }

    private final Handler ui = new Handler(Looper.getMainLooper());
    private FrameLayout root;
    private RdpView view;
    private LinearLayout tools, keys, status;
    private HorizontalScrollView keyScroll;
    private TextView statusText, statusName, snack;
    private ImageView handle, pointerIcon;
    private TextView pointerText;
    private RdpUi m;
    private final TextView[] modBtns = new TextView[4];
    private static final int[] MOD_VK = {0xA2, 0xA4, 0xA0, 0x5B | RdpView.EXT};

    private JSONObject pc;
    private Session session;
    private Dialog dialog;
    private int ime, bottomBar;

    // ---- one connection ----

    // Library calls arrive on its own threads. "this == session" tells an old connection's from the
    // current one's.
    private class Session implements LibFreeRDP.Listener {
        long inst;
        String user, pass;
        boolean login;    // the login is complete; an empty password then means the account has none
        boolean asked;    // it was typed in here, not taken from the saved details
        boolean remember; // save it once the PC has accepted it
        volatile boolean connected, ending;
        volatile Bitmap bitmap;
        int w, h, scale;

        Session(String user, String pass, boolean login) {
            this.user = user;
            this.pass = pass;
            this.login = login;
        }

        boolean current() { return this == session && !ending; }

        void start() {
            int[] d = wantedDisplay();
            w = d[0];
            h = d[1];
            scale = d[2];
            List<String> a = new ArrayList<>();
            String host = pc.optString("host");
            a.add("uniwake");
            a.add("/v:" + (host.contains(":") && !host.startsWith("[") ? "[" + host + "]" : host) + ":" + pc.optInt("port", 3389));
            if (!user.isEmpty()) a.add("/u:" + user);
            if (login) a.add("/p:" + pass);
            a.add("/size:" + w + "x" + h);
            a.add("/scale-desktop:" + scale);
            a.add("/scale-device:" + deviceScale(scale));
            a.add("/bpp:32");
            a.add("/dynamic-resolution");
            a.add("/gfx");
            a.add("/rfx"); // for older Windows, which has no graphics channel
            a.add("/network:auto");
            a.add("/sound");
            a.add("+clipboard");
            a.add("+auto-reconnect");
            a.add("/auto-reconnect-max-retries:10");
            a.add("/timeout:15000");
            if (pc.optBoolean("admin")) a.add("/admin");
            inst = LibFreeRDP.create(RdpActivity.this, a.toArray(new String[0]), this);
            if (inst == 0 || !LibFreeRDP.connect(inst)) {
                showEnd("Remote Desktop couldn't start with these details. Check the address and user name.", false);
            }
        }

        // Ends it in the background; the library may need a moment to close the connection.
        void end() {
            if (ending) return;
            ending = true;
            long i = inst;
            inst = 0;
            if (i != 0) new Thread(() -> LibFreeRDP.end(i), "rdp-end").start();
        }

        @Override
        public void onConnected() {
            connected = true;
            ui.post(() -> {
                if (!current()) return;
                status.setVisibility(View.GONE);
                tools.setVisibility(View.GONE);
                handle.setVisibility(View.VISIBLE);
                clipStamp = 0;
                sendClipboard(40);
                if (remember) saveLogin(user, pass);
                remember = false;
                updateDisplay(1500); // the screen may have turned while connecting
            });
        }

        @Override
        public void onEnded(boolean clean, String name, String text) {
            ui.post(() -> {
                if (!current()) return;
                boolean was = connected;
                end();
                ended(was, clean, name, text);
            });
        }

        @Override
        public void onReconnecting() { ui.post(() -> { if (current()) showBusy("The connection was lost. Reconnecting…"); }); }

        @Override
        public void onDesktopSize(int width, int height) {
            Bitmap b = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888);
            b.setHasAlpha(false);
            bitmap = b;
            ui.post(() -> { if (current()) view.setDesktop(b); });
        }

        @Override
        public void onPaint(int x, int y, int width, int height) {
            Bitmap b = bitmap;
            long i = inst;
            if (b == null || i == 0) return;
            int right = Math.min(b.getWidth(), x + width), bottom = Math.min(b.getHeight(), y + height);
            if (right <= x || bottom <= y) return;
            LibFreeRDP.copyPixels(i, b, x, y, right - x, bottom - y);
            if (status.getVisibility() == View.VISIBLE) ui.post(() -> { if (current()) status.setVisibility(View.GONE); });
            view.postInvalidateOnAnimation();
        }

        @Override
        public boolean onAuthenticate(StringBuilder u, StringBuilder domain, StringBuilder p) {
            String[] r;
            if (login) r = new String[]{user, pass}; // no password, or connecting again after a drop
            else {
                r = ask((answer) -> loginDialog(user, null, answer));
                if (r == null) return false;
                user = r[0];
                pass = r[1];
                remember = r[2] != null;
                login = asked = true;
            }
            if (asked) {
                u.setLength(0);
                domain.setLength(0);
                int s = user.indexOf('\\');
                if (s > 0) domain.append(user, 0, s);
                u.append(user.substring(s + 1));
            }
            p.setLength(0);
            p.append(r[1]);
            return true;
        }

        @Override
        public int onCertificate(String host, String pem, String fingerprint, String subject, boolean otherName, boolean changed) {
            RdpCertificate c = pem == null ? null : new RdpCertificate(pem, otherName);
            if (c != null && c.problem == null) return 2; // trusted: nothing to ask or to remember
            String why = c != null ? c.problem : "This device can't check the PC's certificate.";
            String fp = c != null ? c.fingerprint : fingerprint, name = c != null && !c.names.isEmpty() ? c.names : subject;
            String[] r = ask((answer) -> certificateDialog(host, name, fp, why, changed, answer));
            return r == null ? 0 : r[0].equals("always") ? 1 : 2; // 1: remembered, 2: this time
        }

        // Shows a question and waits, on the library's thread, for its answer (null: cancelled).
        private String[] ask(java.util.function.Consumer<Answer> show) {
            SynchronousQueue<String[]> q = new SynchronousQueue<>();
            ui.post(() -> {
                Answer a = new Answer(q);
                if (current() && !isFinishing()) show.accept(a);
                else a.give(null);
            });
            try {
                String[] r = q.take();
                return r.length == 0 ? null : r;
            } catch (InterruptedException e) {
                return null;
            }
        }

        @Override
        public void onClipboard(String text) {
            ui.post(() -> {
                if (!current()) return;
                String t = text.replace("\r\n", "\n");
                while (t.endsWith("\0")) t = t.substring(0, t.length() - 1);
                if (t.isEmpty() || t.equals(clipText)) return;
                clipText = t;
                try {
                    clipboard().setPrimaryClip(ClipData.newPlainText("Remote Desktop", t));
                } catch (Exception e) {
                    toast("The copied text is too large for this device's clipboard.");
                }
                ClipDescription d = clipboard().getPrimaryClipDescription();
                if (d != null) clipStamp = d.getTimestamp();
            });
        }

        @Override
        public void onPointer(int[] px, int width, int height, int hotX, int hotY) {
            Bitmap b = px == null || width <= 0 || height <= 0 ? null : Bitmap.createBitmap(px, width, height, Bitmap.Config.ARGB_8888);
            ui.post(() -> { if (current()) view.setCursor(b, hotX, hotY, px == null); });
        }

        @Override
        public void onPointerDefault() { ui.post(() -> { if (current()) view.setCursor(null, 0, 0, false); }); }
    }

    private static class Answer {
        private final SynchronousQueue<String[]> q;
        private boolean given;

        Answer(SynchronousQueue<String[]> q) { this.q = q; }

        void give(String[] r) {
            if (given) return;
            given = true;
            new Thread(() -> {
                try { q.put(r == null ? new String[0] : r); } catch (InterruptedException ignored) { }
            }).start();
        }
    }

    // ---- the screen ----

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().setDecorFitsSystemWindows(false);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        m = new RdpUi(this);
        root = new FrameLayout(this);
        root.setBackgroundColor(Color.BLACK);
        view = new RdpView(this, this);
        root.addView(view, new FrameLayout.LayoutParams(-1, -1));
        buildKeys();
        buildTools();
        buildStatus();
        root.setOnApplyWindowInsetsListener((v, in) -> {
            android.graphics.Insets c = in.getInsets(WindowInsets.Type.displayCutout());
            boolean kb = in.isVisible(WindowInsets.Type.ime());
            ime = kb ? in.getInsets(WindowInsets.Type.ime()).bottom : 0;
            root.setPadding(c.left, c.top, c.right, 0);
            ((FrameLayout.LayoutParams) view.getLayoutParams()).bottomMargin = c.bottom;
            FrameLayout.LayoutParams k = (FrameLayout.LayoutParams) keyScroll.getLayoutParams();
            k.bottomMargin = ime;
            keyScroll.setLayoutParams(k);
            keyScroll.setVisibility(kb && live() ? View.VISIBLE : View.GONE); // not while a question is typed in
            view.setCovered(kb ? ime + dp(KEYS) - c.bottom : 0);
            if (!kb) hideBars(); // the keyboard brings the navigation bar back
            return WindowInsets.CONSUMED;
        });
        setContentView(root);
        view.setTouchpad(getSharedPreferences("rdp", MODE_PRIVATE).getBoolean("touchpad", true));
        showPointerMode();
        hideBars();
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::back);
        }
        clipboard().addPrimaryClipChangedListener(clipChanged);
        openNext();
    }

    @SuppressWarnings("deprecation")
    @Override
    public void onBackPressed() { back(); }

    // Back never ends a session by accident: it shows the tools, where Disconnect is.
    private void back() {
        if (session == null || !session.connected) { leave(); return; }
        if (tools.getVisibility() != View.VISIBLE) showTools(true);
        else confirmDisconnect();
    }

    @Override
    protected void onNewIntent(Intent i) {
        super.onNewIntent(i);
        openNext();
    }

    private void openNext() {
        JSONObject n = next;
        next = null;
        if (n == null) {
            if (session == null) finish(); // Android restored the screen without its session
            return;
        }
        if (session != null && !session.ending && pc != null && n.optString("id").equals(pc.optString("id"))
                && n.toString().equals(pc.toString())) return; // back to the open session
        pc = n;
        setTitle(pc.optString("name"));
        connect(pc.optString("user"), pc.optString("pass"), pc.optBoolean("login"));
    }

    private void connect(String user, String pass, boolean login) {
        if (session != null) session.end();
        closeDialog();
        view.setDesktop(null);
        for (int i = 0; i < 4; i++) setModifier(i, false);
        handle.setVisibility(View.GONE);
        tools.setVisibility(View.GONE);
        showBusy("Connecting…");
        session = new Session(user, pass, login);
        Session s = session;
        root.post(() -> { if (s == session && !s.ending) s.start(); }); // after the layout, for its size
    }

    private void leave() {
        if (session != null) session.end();
        finishAndRemoveTask();
    }

    @Override
    protected void onDestroy() {
        clipboard().removePrimaryClipChangedListener(clipChanged);
        ui.removeCallbacksAndMessages(null);
        closeDialog();
        if (session != null) session.end();
        super.onDestroy();
    }

    @Override
    protected void onStart() {
        super.onStart();
        if (session != null && session.inst != 0) LibFreeRDP.foreground(session.inst, true);
    }

    @Override
    protected void onStop() {
        super.onStop();
        if (session != null && session.inst != 0) LibFreeRDP.foreground(session.inst, false);
    }

    @Override
    public void onWindowFocusChanged(boolean has) {
        super.onWindowFocusChanged(has);
        if (!has) return;
        if (ime == 0) hideBars();
        sendClipboard(0); // Android lets an app read the clipboard only while it is in front
    }

    @Override
    public void onConfigurationChanged(Configuration c) {
        super.onConfigurationChanged(c);
        updateDisplay(600);
    }

    private void hideBars() {
        WindowInsetsController c = getWindow().getInsetsController();
        if (c == null) return;
        c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
        c.hide(WindowInsets.Type.systemBars());
    }

    // ---- display ----

    private static final String[] RES = {"", "75", "50", "1280x720", "1600x900", "1920x1080", "2560x1440", "3840x2160"};
    private static final int[] SCALES = {0, 100, 125, 150, 175, 200, 225, 250, 300, 350, 400};

    // Width, height and scale to ask for now: the chosen ones, or worked out from this screen.
    private int[] wantedDisplay() {
        Rect r = getWindowManager().getCurrentWindowMetrics().getBounds();
        android.graphics.Insets c = getWindowManager().getCurrentWindowMetrics().getWindowInsets().getInsets(WindowInsets.Type.displayCutout());
        int w = r.width() - c.left - c.right, h = r.height() - c.top - c.bottom;
        float density = getResources().getDisplayMetrics().density;
        String res = pc.optString("res");
        if (res.equals("75") || res.equals("50")) {
            int p = Integer.parseInt(res);
            w = w * p / 100;
            h = h * p / 100;
            density = density * p / 100;
        } else if (res.contains("x")) {
            float full = Math.max(w, h);
            String[] s = res.split("x");
            w = Integer.parseInt(s[0]);
            h = Integer.parseInt(s[1]);
            density = density * Math.max(w, h) / full;
        }
        w = Math.max(640, Math.min(8192, w)) & ~3; // whole multiples of 4 suit every server
        h = Math.max(480, Math.min(8192, h)) & ~1;
        int scale = pc.optInt("scale");
        if (scale == 0) {
            // As on a Retina display: every pixel is used, and things are drawn larger to match. No
            // larger than leaves Windows 600 units on the short side, which its windows need.
            scale = (int) Math.min(density * 100, Math.min(w, h) / 6f);
            scale = Math.max(100, Math.min(500, scale / 25 * 25));
        }
        return new int[]{w, h, scale};
    }

    private static int deviceScale(int s) { return s < 125 ? 100 : s < 165 ? 140 : 180; }

    private boolean changedByHand;
    private final Runnable applyDisplay = () -> {
        Session s = session;
        if (s == null || s.ending || !s.connected || s.inst == 0) return;
        int[] d = wantedDisplay();
        if (d[0] == s.w && d[1] == s.h && d[2] == s.scale) return;
        if (LibFreeRDP.display(s.inst, d[0], d[1], d[2], deviceScale(d[2]))) {
            s.w = d[0];
            s.h = d[1];
            s.scale = d[2];
        } else if (changedByHand) connect(s.user, s.pass, s.login || !s.pass.isEmpty()); // an older Windows
        changedByHand = false;
    };

    private void updateDisplay(long delay) {
        ui.removeCallbacks(applyDisplay);
        ui.postDelayed(applyDisplay, delay);
    }

    private String resName(String r) {
        switch (r) {
            case "": return "Match this screen";
            case "75": return "75% of this screen";
            case "50": return "50% of this screen";
            default: return r.replace("x", " × ");
        }
    }

    private void displayDialog() {
        List<String> res = new ArrayList<>(List.of(RES)), names = new ArrayList<>();
        String cur = pc.optString("res");
        if (!res.contains(cur)) res.add(cur);
        for (String r : res) names.add(resName(r));
        List<Integer> scales = new ArrayList<>();
        for (int s : SCALES) scales.add(s);
        if (!scales.contains(pc.optInt("scale"))) scales.add(pc.optInt("scale"));
        List<String> scaleNames = new ArrayList<>();
        for (int s : scales) scaleNames.add(s == 0 ? "Automatic (Retina style)" : s + "%");
        int[] pick = {res.indexOf(cur), scales.indexOf(pc.optInt("scale"))};
        RdpUi.Box b = m.new Box(R.drawable.ic_display, "Display");
        if (session != null) b.message("Now " + session.w + " × " + session.h + " at " + session.scale + "%");
        m.choice(b.body(), "Resolution", names, pick[0], i -> pick[0] = i);
        m.choice(b.body(), "Scaling", scaleNames, pick[1], i -> pick[1] = i);
        show(b.negative("Cancel", null).positive("Apply", () -> {
            String r = res.get(pick[0]);
            int s = scales.get(pick[1]);
            try {
                pc.put("res", r).put("scale", s);
                MainActivity.tellCore("display\t" + new JSONObject().put("id", pc.optString("id")).put("res", r).put("scale", s));
            } catch (Exception ignored) {
            }
            changedByHand = true;
            updateDisplay(100);
        }));
    }

    // ---- clipboard ----

    private String clipText = ""; // the last text sent or received
    private long clipStamp;
    private final ClipboardManager.OnPrimaryClipChangedListener clipChanged = () -> { if (hasWindowFocus()) sendClipboard(0); };

    private ClipboardManager clipboard() { return getSystemService(ClipboardManager.class); }

    // Gives the PC this device's clipboard text if it is new. Right after connecting the PC may not
    // be ready for it yet: tries again a few times.
    private void sendClipboard(int tries) {
        Session s = session;
        if (s == null || !s.connected || s.inst == 0) return;
        if (!LibFreeRDP.clipboardReady(s.inst)) {
            if (tries > 0) ui.postDelayed(() -> { if (s == session) sendClipboard(tries - 1); }, 500);
            return;
        }
        if (!hasWindowFocus()) return;
        ClipDescription d = clipboard().getPrimaryClipDescription();
        // Looked at only when it changed: Android tells the user each time an app reads it.
        if (d == null || d.getTimestamp() == clipStamp || !(d.hasMimeType("text/*"))) return;
        clipStamp = d.getTimestamp();
        ClipData c = clipboard().getPrimaryClip();
        if (c == null || c.getItemCount() == 0) return;
        CharSequence t = c.getItemAt(0).coerceToText(this);
        if (t == null || t.length() == 0) return;
        clipText = t.toString();
        LibFreeRDP.clipboard(s.inst, clipText);
    }

    private void ctrl(char c) {
        key(0xA2, true);
        key(c, true);
        key(c, false);
        key(0xA2, false);
    }

    // ---- input ----

    @Override
    public void mouse(int x, int y, int flags) { if (live()) LibFreeRDP.mouse(session.inst, x, y, flags); }

    @Override
    public void key(int vk, boolean down) { if (live()) LibFreeRDP.key(session.inst, vk, down); }

    @Override
    public void unicode(char c, boolean down) { if (live()) LibFreeRDP.unicode(session.inst, c, down); }

    @Override
    public boolean takesUnicode() { return live() && LibFreeRDP.takesUnicode(session.inst); }

    @Override
    public void modifiersUsed() { for (int i = 0; i < 4; i++) setModifier(i, false); }

    private boolean live() { return session != null && session.connected && session.inst != 0; }

    private void setModifier(int i, boolean on) {
        if (((view.modifiers >> i) & 1) == (on ? 1 : 0)) return;
        view.modifiers ^= 1 << i;
        key(MOD_VK[i], on);
        modBtns[i].setBackground(m.press(on ? m.primary : m.high, on ? m.onPrimary : m.text, 10));
        modBtns[i].setTextColor(on ? m.onPrimary : m.text);
    }

    private void keyboard() {
        view.requestFocus();
        if (ime > 0) getSystemService(InputMethodManager.class).hideSoftInputFromWindow(view.getWindowToken(), 0);
        else getSystemService(InputMethodManager.class).showSoftInput(view, 0);
    }

    // ---- parts of the screen ----

    private static final int KEYS = 54; // the height of the key bar, in dp

    private int dp(float v) { return m.dp(v); }

    // A key of the key bar.
    private TextView button(LinearLayout to, String text, String says, Runnable r) {
        TextView t = m.label(text, 14, m.text);
        t.setContentDescription(says);
        t.setGravity(Gravity.CENTER);
        t.setSingleLine();
        t.setMinWidth(dp(44));
        t.setPadding(dp(12), 0, dp(12), 0);
        t.setBackground(m.press(m.high, m.text, 10));
        t.setOnClickListener(v -> r.run());
        t.setFocusable(false); // the keyboard stays with the session
        LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(-2, dp(42));
        p.setMargins(dp(3), dp(6), dp(3), dp(6));
        to.addView(t, p);
        return t;
    }

    // An icon with its name below, in the bar at the top.
    private LinearLayout tool(int icon, String text, String says, Runnable r) {
        LinearLayout l = m.column();
        l.setGravity(Gravity.CENTER);
        l.setContentDescription(says);
        l.setBackground(m.press(0, m.text, 20));
        LinearLayout.LayoutParams ip = new LinearLayout.LayoutParams(dp(24), dp(24));
        ip.gravity = Gravity.CENTER_HORIZONTAL;
        l.addView(m.icon(icon, m.text), ip);
        TextView t = m.label(text, 12, m.text2);
        t.setSingleLine();
        t.setPadding(0, dp(4), 0, 0);
        LinearLayout.LayoutParams tp = new LinearLayout.LayoutParams(-2, -2);
        tp.gravity = Gravity.CENTER_HORIZONTAL;
        l.addView(t, tp);
        l.setOnClickListener(v -> r.run());
        l.setFocusable(false);
        tools.addView(l, new LinearLayout.LayoutParams(dp(78), dp(60)));
        return l;
    }

    private void showPointerMode() {
        pointerIcon.setImageResource(view.touchpad ? R.drawable.ic_touch : R.drawable.ic_mouse);
        pointerText.setText(view.touchpad ? "Touch" : "Pointer");
    }

    private void buildTools() {
        tools = new LinearLayout(this);
        tools.setGravity(Gravity.CENTER);
        tools.setBackground(m.round(m.surface, 28));
        tools.setElevation(dp(6));
        tools.setPadding(dp(8), dp(6), dp(8), dp(6));
        tool(R.drawable.ic_keyboard, "Keyboard", "Show or hide the keyboard", () -> { showTools(false); keyboard(); });
        LinearLayout p = tool(R.drawable.ic_mouse, "Pointer", "Switch between touching the desktop and moving a pointer", () -> {
            view.setTouchpad(!view.touchpad);
            showPointerMode();
            getSharedPreferences("rdp", MODE_PRIVATE).edit().putBoolean("touchpad", view.touchpad).apply();
            toast(view.touchpad ? "Pointer mode\nSlide to move it and tap to click. Tap with two fingers to right-click. Tap, then touch again and slide to drag."
                    : "Touch mode\nTap to click and hold to right-click. Hold, then slide to drag.");
            showTools(false);
        });
        pointerIcon = (ImageView) p.getChildAt(0);
        pointerText = (TextView) p.getChildAt(1);
        tool(R.drawable.ic_display, "Display", "Resolution and scaling", () -> { showTools(false); displayDialog(); });
        LinearLayout x = tool(R.drawable.ic_power, "Disconnect", "Disconnect", this::confirmDisconnect);
        ((ImageView) x.getChildAt(0)).setImageTintList(ColorStateList.valueOf(m.error));
        tools.setVisibility(View.GONE);
        FrameLayout.LayoutParams tp = new FrameLayout.LayoutParams(-2, -2, Gravity.TOP | Gravity.CENTER_HORIZONTAL);
        tp.topMargin = dp(8);
        root.addView(tools, tp);

        handle = m.icon(R.drawable.ic_more, m.text);
        handle.setContentDescription("Session tools");
        handle.setScaleType(ImageView.ScaleType.CENTER);
        GradientDrawable g = m.round(RdpUi.alpha(m.surface, 0xB3), 0);
        g.setCornerRadii(new float[]{0, 0, 0, 0, dp(14), dp(14), dp(14), dp(14)});
        handle.setBackground(g);
        handle.setFocusable(false);
        handle.setOnClickListener(v -> showTools(true));
        handle.setVisibility(View.GONE);
        root.addView(handle, new FrameLayout.LayoutParams(dp(64), dp(28), Gravity.TOP | Gravity.CENTER_HORIZONTAL));

        snack = m.label("", 14, 0xFF1C1B1F);
        snack.setBackground(m.round(m.text, 12));
        snack.setElevation(dp(6));
        snack.setLineSpacing(dp(3), 1);
        snack.setMaxWidth(dp(420));
        snack.setPadding(dp(16), dp(14), dp(16), dp(14));
        snack.setOnClickListener(v -> snack.setVisibility(View.GONE));
        snack.setVisibility(View.GONE);
        FrameLayout.LayoutParams sp = new FrameLayout.LayoutParams(-2, -2, Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        sp.setMargins(dp(16), 0, dp(16), dp(32));
        root.addView(snack, sp);
    }

    private final Runnable hideTools = () -> showTools(false);

    private void showTools(boolean on) {
        ui.removeCallbacks(hideTools);
        if (on && tools.getVisibility() != View.VISIBLE) {
            tools.setAlpha(0);
            tools.setTranslationY(-dp(24));
            tools.animate().alpha(1).translationY(0).setDuration(180);
        }
        tools.setVisibility(on ? View.VISIBLE : View.GONE);
        handle.setVisibility(on || session == null || !session.connected ? View.GONE : View.VISIBLE);
        if (on) ui.postDelayed(hideTools, 6000);
    }

    private void buildKeys() {
        keys = new LinearLayout(this);
        keys.setPadding(dp(3), 0, dp(3), 0);
        String[] mods = {"Ctrl", "Alt", "Shift", "Win"};
        button(keys, "Esc", "Escape", () -> view.tap(0x1B));
        button(keys, "Tab", "Tab", () -> view.tap(0x09));
        for (int i = 0; i < 4; i++) {
            int n = i;
            modBtns[i] = button(keys, mods[i], mods[i], () -> {
                boolean on = ((view.modifiers >> n) & 1) == 0;
                setModifier(n, on);
            });
        }
        button(keys, "Copy", "Copy", () -> ctrl('C'));
        button(keys, "Cut", "Cut", () -> ctrl('X'));
        button(keys, "Paste", "Paste", () -> {
            sendClipboard(0);
            ui.postDelayed(() -> ctrl('V'), 200); // after the PC took the new text
        });
        Object[][] more = {{"←", "Left", 0x125}, {"↑", "Up", 0x126}, {"↓", "Down", 0x128}, {"→", "Right", 0x127},
                {"Del", "Delete", 0x12E}, {"Home", "Home", 0x124}, {"End", "End", 0x123}, {"PgUp", "Page up", 0x121},
                {"PgDn", "Page down", 0x122}, {"Ins", "Insert", 0x12D}, {"PrtSc", "Print screen", 0x12C}, {"Menu", "Menu", 0x15D}};
        for (Object[] k : more) button(keys, (String) k[0], (String) k[1], () -> view.tap((Integer) k[2]));
        button(keys, "Ctrl+Alt+Del", "Control Alt Delete", () -> {
            int[] c = {0xA2, 0xA4, 0x23 | RdpView.EXT}; // Remote Desktop's stand-in for it is Ctrl+Alt+End
            for (int k : c) key(k, true);
            for (int i = 2; i >= 0; i--) key(c[i], false);
        });
        for (int f = 1; f <= 12; f++) {
            int vk = 0x6F + f;
            button(keys, "F" + f, "F" + f, () -> view.tap(vk));
        }
        keyScroll = new HorizontalScrollView(this);
        keyScroll.setHorizontalScrollBarEnabled(false);
        keyScroll.setBackgroundColor(m.surface);
        keyScroll.addView(keys);
        keyScroll.setVisibility(View.GONE);
        root.addView(keyScroll, new FrameLayout.LayoutParams(-1, dp(KEYS), Gravity.BOTTOM));
    }

    private void buildStatus() {
        status = m.column();
        status.setGravity(Gravity.CENTER);
        FrameLayout f = new FrameLayout(this);
        ImageView i = m.icon(R.drawable.ic_display, m.onTonal);
        i.setBackground(m.round(m.tonal, 32));
        i.setPadding(dp(18), dp(18), dp(18), dp(18));
        f.addView(m.busy(), new FrameLayout.LayoutParams(dp(96), dp(96), Gravity.CENTER));
        f.addView(i, new FrameLayout.LayoutParams(dp(64), dp(64), Gravity.CENTER));
        LinearLayout.LayoutParams fp = new LinearLayout.LayoutParams(dp(96), dp(96));
        fp.gravity = Gravity.CENTER_HORIZONTAL;
        status.addView(f, fp);
        statusName = m.label("", 24, m.text);
        statusName.setGravity(Gravity.CENTER);
        statusName.setPadding(dp(32), dp(20), dp(32), 0);
        status.addView(statusName);
        statusText = m.label("", 14, m.text2);
        statusText.setGravity(Gravity.CENTER);
        statusText.setPadding(dp(32), dp(6), dp(32), dp(28));
        status.addView(statusText);
        TextView b = m.button("Cancel", m.tonal, m.onTonal);
        b.setOnClickListener(v -> leave());
        LinearLayout.LayoutParams bp = new LinearLayout.LayoutParams(-2, dp(40));
        bp.gravity = Gravity.CENTER_HORIZONTAL;
        status.addView(b, bp);
        root.addView(status, new FrameLayout.LayoutParams(-1, -2, Gravity.CENTER));
    }

    private void showBusy(String text) {
        statusName.setText(pc.optString("name"));
        statusText.setText(text);
        status.setVisibility(View.VISIBLE);
    }

    // ---- questions ----

    private final Runnable hideSnack = () -> snack.setVisibility(View.GONE);

    // A note at the bottom; Android's own toasts cut off after two lines.
    private void toast(String s) {
        ui.removeCallbacks(hideSnack);
        snack.setText(s);
        snack.setVisibility(View.VISIBLE);
        ui.postDelayed(hideSnack, 7000);
    }

    private void closeDialog() {
        if (dialog != null) dialog.dismiss();
        dialog = null;
    }

    private void show(RdpUi.Box b) {
        closeDialog();
        // "Connecting" would otherwise show around the question
        status.setAlpha(0);
        dialog = b.show(() -> status.setAlpha(1));
    }

    // Uniwake's core keeps it, the password encrypted, with this PC's other details.
    private void saveLogin(String user, String pass) {
        try {
            pc.put("user", user).put("pass", pass).put("login", true);
            MainActivity.tellCore("login\t" + new JSONObject().put("id", pc.optString("id")).put("user", user).put("pass", pass));
        } catch (Exception ignored) {
        }
    }

    private void loginDialog(String user, String problem, Answer answer) {
        RdpUi.Box b = m.new Box(R.drawable.ic_lock, "Log in to " + pc.optString("name"));
        if (problem != null) {
            TextView p = m.label(problem, 14, m.error);
            p.setPadding(0, 0, 0, dp(4));
            b.body().addView(p);
        }
        EditText u = m.edit(b.body(), "User name", user, false), p = m.edit(b.body(), "Password", "", true);
        TextView hint = m.label("Leave it empty if the account has no password", 12, m.text2);
        hint.setPadding(dp(16), dp(4), dp(16), dp(8));
        b.body().addView(hint);
        CheckBox keep = m.check("Remember this login", true);
        b.body().addView(keep, new LinearLayout.LayoutParams(-1, -2));
        show(b.positive("Connect", () -> answer.give(new String[]{u.getText().toString().trim(), p.getText().toString(), keep.isChecked() ? "1" : null}))
                .negative("Cancel", () -> { answer.give(null); leave(); })
                .onCancel(() -> { answer.give(null); leave(); })
                .onDismiss(() -> answer.give(null)));
        p.setOnEditorActionListener((v, id, e) -> b.press());
        (user.isEmpty() ? u : p).requestFocus();
    }

    private void certificateDialog(String host, String subject, String fingerprint, String why, boolean changed, Answer answer) {
        String text = why + (changed
                ? " It is also not the one you accepted before. That is normal after Windows was reinstalled or renewed it. Otherwise something else may be answering at this address."
                : " Accept it if this is your PC. You are asked again only if it changes.");
        show(m.new Box(R.drawable.ic_shield, changed ? "The PC's certificate changed" : "Connect to this PC?").message(text)
                .details("Address\n" + host + "\n\nCertificate\n" + subject + "\n\nSHA-256 fingerprint\n" + fingerprint)
                .positive("Accept", () -> answer.give(new String[]{"always"}))
                .neutral("Just once", () -> answer.give(new String[]{"once"}))
                .negative("Cancel", () -> { answer.give(null); leave(); })
                .onCancel(() -> { answer.give(null); leave(); })
                .onDismiss(() -> answer.give(null)));
    }

    private void confirmDisconnect() {
        show(m.new Box(R.drawable.ic_power, "Disconnect from " + pc.optString("name") + "?")
                .message("Programs on the PC keep running.")
                .positive("Disconnect", this::leave)
                .negative("Stay", null));
    }

    // ---- the end ----

    private void ended(boolean was, boolean clean, String name, String text) {
        String n = name == null ? "" : name;
        if (n.contains("CONNECT_CANCELLED") || n.contains("LOGOFF_BY_USER") || n.contains("RPC_INITIATED_DISCONNECT")) { leave(); return; }
        if (n.contains("LOGON_FAILURE") || n.contains("WRONG_PASSWORD") || n.contains("NO_OR_MISSING_CREDENTIALS")) {
            handle.setVisibility(View.GONE);
            status.setVisibility(View.GONE);
            Session old = session;
            SynchronousQueue<String[]> q = new SynchronousQueue<>();
            Answer a = new Answer(q) {
                @Override
                void give(String[] r) {
                    if (r == null) return;
                    connect(r[0], r[1], true);
                    session.asked = true;
                    session.remember = r[2] != null;
                }
            };
            loginDialog(old.user, "The PC didn't accept the user name or password.", a);
            return;
        }
        String why;
        if (n.contains("DNS")) why = "The address wasn't found. Check it, and that Tailscale or your VPN is on if the address needs it.";
        else if (n.contains("ACCOUNT_RESTRICTION")) why = "Windows refused this account over Remote Desktop. For an account without a password, the PC must allow that (security option \"Limit local account use of blank passwords to console logon only\").";
        else if (n.contains("LOCKED_OUT")) why = "The account is locked after too many wrong passwords. Try again later.";
        else if (n.contains("PASSWORD_EXPIRED") || n.contains("PASSWORD_MUST_CHANGE") || n.contains("PASSWORD_CERTAINLY_EXPIRED")) why = "The account's password has expired. Change it on the PC first.";
        else if (n.contains("LOGON_TYPE_NOT_GRANTED") || n.contains("INSUFFICIENT_PRIVILEGES") || n.contains("ACCESS_DENIED"))
            why = "This account isn't allowed to use Remote Desktop on the PC" + (pc.optBoolean("admin") ? ". An admin session needs an administrator account." : ".");
        else if (n.contains("DISCONNECTED_BY_OTHER")) why = "Another device connected to this session.";
        else if (n.contains("IDLE_TIMEOUT")) why = "The PC ended the session because nothing happened for a while.";
        else if (!was && (n.contains("CONNECT_FAILED") || n.contains("TRANSPORT") || n.contains("TIMEOUT")))
            why = "The PC doesn't answer. Check that it is awake, that Remote Desktop is on, and that this device can reach it (Tailscale, VPN or the same network).";
        else why = (was ? "The connection ended." : "The connection failed.") + (text == null || text.isEmpty() ? "" : "\n\n" + text) + (n.isEmpty() ? "" : "\n(" + n + ")");
        showEnd(why, true);
    }

    private void showEnd(String message, boolean retry) {
        handle.setVisibility(View.GONE);
        tools.setVisibility(View.GONE);
        status.setVisibility(View.GONE);
        Session s = session;
        RdpUi.Box b = m.new Box(R.drawable.ic_display, pc.optString("name")).message(message)
                .negative("Close", this::leave)
                .onCancel(this::leave);
        if (retry) b.positive("Try again", () -> connect(s.user, s.pass, s.login || !s.pass.isEmpty()));
        show(b);
    }
}
