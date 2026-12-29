package com.github.misal1337.uniwake;

// Shows the remote desktop and turns touches, a mouse and keyboards into Remote Desktop input.

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Matrix;
import android.graphics.Paint;
import android.graphics.Path;
import android.text.InputType;
import android.view.HapticFeedbackConstants;
import android.view.InputDevice;
import android.view.KeyCharacterMap;
import android.view.KeyEvent;
import android.view.MotionEvent;
import android.view.PointerIcon;
import android.view.View;
import android.view.ViewConfiguration;
import android.view.inputmethod.BaseInputConnection;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputConnection;

class RdpView extends View {
    interface Out {
        void mouse(int x, int y, int flags);
        void key(int vk, boolean down);
        void unicode(char c, boolean down);
        boolean takesUnicode(); // Windows does; sending it to a server that does not ends the session
        void modifiersUsed(); // the on-screen Ctrl, Alt, Shift and Win are released
    }

    static final int MOVE = 0x0800, DOWN = 0x8000, LEFT = 0x1000, RIGHT = 0x2000, MIDDLE = 0x4000,
            WHEEL = 0x0200, HWHEEL = 0x0400, WHEEL_NEGATIVE = 0x0100;
    static final int EXT = 0x100; // an "extended" key, for LibFreeRDP.key

    private final Out out;
    private volatile Bitmap desktop;
    private Bitmap cursor;
    private int hotX, hotY;
    private boolean cursorHidden;
    private final Path arrow = new Path();
    private final Paint smooth = new Paint(Paint.FILTER_BITMAP_FLAG), sharp = new Paint(), line = new Paint(Paint.ANTI_ALIAS_FLAG);

    boolean touchpad;         // the finger moves a pointer, instead of clicking where it touches
    int modifiers;            // on-screen keys held: 1 Ctrl, 2 Alt, 4 Shift, 8 Win
    private int covered;      // pixels at the bottom under the keyboard and the key bar
    private float fit = 1, zoom = 1, offX, offY; // desktop -> view: x * fit * zoom + offX
    private float px, py;     // the pointer, in desktop pixels
    private boolean mouseInUse;

    RdpView(Context c, Out o) {
        super(c);
        out = o;
        setFocusable(true);
        setFocusableInTouchMode(true);
        setDefaultFocusHighlightEnabled(false);
        float d = getResources().getDisplayMetrics().density;
        slop = ViewConfiguration.get(c).getScaledTouchSlop();
        wheelStep = 24 * d;
        float[] p = {0, 0, 0, 17, 4, 13.5f, 6.8f, 20, 9.4f, 18.9f, 6.7f, 12.6f, 12, 12.6f};
        arrow.moveTo(0, 0);
        for (int i = 2; i < p.length; i += 2) arrow.lineTo(p[i] * d, p[i + 1] * d);
        arrow.close();
    }

    // ---- picture ----

    void setDesktop(Bitmap b) {
        boolean same = desktop != null && b != null && desktop.getWidth() == b.getWidth() && desktop.getHeight() == b.getHeight();
        desktop = b;
        if (b != null && !same) {
            px = b.getWidth() / 2f;
            py = b.getHeight() / 2f;
            zoom = 1;
        }
        layoutDesktop();
    }

    void setCursor(Bitmap b, int hx, int hy, boolean hidden) {
        cursor = b;
        hotX = hx;
        hotY = hy;
        cursorHidden = hidden;
        PointerIcon icon = null;
        if (hidden) icon = PointerIcon.getSystemIcon(getContext(), PointerIcon.TYPE_NULL);
        else if (b != null) {
            float s = Math.max(1, scale());
            Bitmap big = s < 1.2f ? b : Bitmap.createScaledBitmap(b, Math.round(b.getWidth() * s), Math.round(b.getHeight() * s), true);
            icon = PointerIcon.create(big, Math.min(hx * s, big.getWidth() - 1), Math.min(hy * s, big.getHeight() - 1));
        }
        setPointerIcon(icon);
        invalidate();
    }

    void setTouchpad(boolean on) {
        touchpad = on;
        invalidate();
    }

    // The part of the view under the keyboard. The picture keeps its size and can be moved up.
    void setCovered(int bottom) {
        if (covered == bottom) return;
        covered = bottom;
        showPointer();
        clamp();
    }

    private float scale() { return fit * zoom; }

    @Override
    protected void onSizeChanged(int w, int h, int ow, int oh) { layoutDesktop(); }

    private void layoutDesktop() {
        Bitmap b = desktop;
        if (b == null || getWidth() == 0 || getHeight() == 0) return;
        fit = Math.min(getWidth() / (float) b.getWidth(), getHeight() / (float) b.getHeight());
        if (Math.abs(fit - 1) < 0.01f) fit = 1; // pixel for pixel
        clamp();
    }

    private void clamp() {
        Bitmap b = desktop;
        if (b == null) return;
        float w = b.getWidth() * scale(), h = b.getHeight() * scale(), vw = getWidth(), vh = getHeight(), free = vh - covered;
        offX = w <= vw ? Math.round((vw - w) / 2) : Math.max(vw - w, Math.min(0, offX));
        if (covered == 0 && h <= vh) offY = Math.round((vh - h) / 2);
        else if (h <= free) offY = Math.round((free - h) / 2);
        else offY = Math.max(free - h, Math.min(0, offY));
        invalidate();
    }

    // Moves the picture so that the pointer can be seen.
    private void showPointer() {
        float m = 3 * wheelStep, x = px * scale() + offX, y = py * scale() + offY, bottom = getHeight() - covered;
        if (x < m) offX += m - x;
        if (x > getWidth() - m) offX -= x - (getWidth() - m);
        if (y < m) offY += m - y;
        if (y > bottom - m) offY -= y - (bottom - m);
        clamp();
    }

    private void zoomBy(float f, float fx, float fy) {
        float old = scale();
        zoom = Math.max(1, Math.min(8, zoom * f));
        if (zoom < 1.02f && f < 1) zoom = 1;
        float r = scale() / old;
        offX = fx - (fx - offX) * r;
        offY = fy - (fy - offY) * r;
        clamp();
    }

    @Override
    protected void onDraw(Canvas c) {
        Bitmap b = desktop;
        if (b == null) return;
        Matrix m = new Matrix();
        m.setScale(scale(), scale());
        m.postTranslate(offX, offY);
        c.drawBitmap(b, m, scale() == 1 ? sharp : smooth);
        if (!touchpad || mouseInUse || cursorHidden) return;
        c.save();
        c.translate(px * scale() + offX, py * scale() + offY);
        if (cursor != null) {
            float s = Math.max(scale(), 1);
            c.scale(s, s);
            c.drawBitmap(cursor, -hotX, -hotY, smooth);
        } else {
            line.setStyle(Paint.Style.FILL);
            line.setColor(0xFFFFFFFF);
            c.drawPath(arrow, line);
            line.setStyle(Paint.Style.STROKE);
            line.setStrokeWidth(getResources().getDisplayMetrics().density);
            line.setColor(0xFF000000);
            c.drawPath(arrow, line);
        }
        c.restore();
    }

    // ---- pointer ----

    private void moveTo(float x, float y) {
        Bitmap b = desktop;
        if (b == null) return;
        px = Math.max(0, Math.min(b.getWidth() - 1, x));
        py = Math.max(0, Math.min(b.getHeight() - 1, y));
        out.mouse((int) px, (int) py, MOVE);
    }

    private void moveToView(float vx, float vy) { moveTo((vx - offX) / scale(), (vy - offY) / scale()); }

    private void button(int which, boolean down) { out.mouse((int) px, (int) py, which | (down ? DOWN : 0)); }

    private void click(int which) {
        button(which, true);
        button(which, false);
        if (modifiers != 0) out.modifiersUsed();
    }

    // One notch is 120; the value goes in nine bits, negative ones as two's complement.
    private void wheel(int kind, int amount) {
        while (amount != 0) {
            int a = Math.max(-120, Math.min(120, amount));
            out.mouse((int) px, (int) py, kind | (a < 0 ? WHEEL_NEGATIVE : 0) | (a & 0xFF));
            amount -= a;
        }
    }

    // ---- touch ----

    private static final int NONE = 0, WAIT = 1, DRAG = 2, PAN = 3, SCROLL = 4, POINTER = 5, TWO = 6, PINCH = 7, DONE = 8, HELD = 9;
    private final float slop, wheelStep;
    private int state = NONE;
    private float startX, startY, lastX, lastY, startSpan, lastSpan, restX, restY;
    private long lastTap;
    private boolean tapDrag;

    private final Runnable longPress = () -> {
        if (state != WAIT) return;
        performHapticFeedback(HapticFeedbackConstants.LONG_PRESS);
        state = HELD; // lifting now is a right click, moving is a drag
    };

    private static float mean(MotionEvent e, boolean x) {
        float s = 0;
        int n = 0;
        for (int i = 0; i < e.getPointerCount(); i++) {
            if (e.getActionMasked() == MotionEvent.ACTION_POINTER_UP && i == e.getActionIndex()) continue;
            s += x ? e.getX(i) : e.getY(i);
            n++;
        }
        return s / Math.max(1, n);
    }

    private static float span(MotionEvent e) {
        return e.getPointerCount() < 2 ? 0 : (float) Math.hypot(e.getX(0) - e.getX(1), e.getY(0) - e.getY(1));
    }

    private void scrollBy(float dx, float dy) {
        restX -= dx * 120 / wheelStep;
        restY += dy * 120 / wheelStep;
        if (Math.abs(restY) >= 30) { wheel(WHEEL, (int) restY); restY -= (int) restY; }
        if (Math.abs(restX) >= 30) { wheel(HWHEEL, (int) restX); restX -= (int) restX; }
    }

    @Override
    public boolean onTouchEvent(MotionEvent e) {
        if (desktop == null) return true;
        if (e.isFromSource(InputDevice.SOURCE_MOUSE)) return onMouse(e);
        if (mouseInUse) { mouseInUse = false; invalidate(); }
        float x = mean(e, true), y = mean(e, false);
        switch (e.getActionMasked()) {
            case MotionEvent.ACTION_DOWN:
                requestFocus();
                tapDrag = touchpad && e.getEventTime() - lastTap < ViewConfiguration.getDoubleTapTimeout();
                state = WAIT;
                startX = x;
                startY = y;
                restX = restY = 0;
                postDelayed(longPress, ViewConfiguration.getLongPressTimeout());
                break;
            case MotionEvent.ACTION_POINTER_DOWN:
                removeCallbacks(longPress);
                if (state == DRAG) button(LEFT, false);
                state = e.getPointerCount() == 2 && state != DRAG ? TWO : DONE;
                startX = x;
                startY = y;
                startSpan = lastSpan = span(e);
                if (!touchpad) moveToView(x, y); // the wheel turns what is under the fingers
                break;
            case MotionEvent.ACTION_MOVE:
                touchMove(e, x, y);
                break;
            case MotionEvent.ACTION_POINTER_UP:
                if (state == TWO) click(RIGHT); // a two-finger tap
                state = DONE;
                break;
            case MotionEvent.ACTION_UP:
                removeCallbacks(longPress);
                if (state == WAIT) {
                    if (!touchpad) moveToView(x, y);
                    click(LEFT);
                    lastTap = e.getEventTime();
                } else if (state == HELD) {
                    if (!touchpad) moveToView(startX, startY);
                    click(RIGHT);
                } else if (state == DRAG) button(LEFT, false);
                state = NONE;
                break;
            case MotionEvent.ACTION_CANCEL:
                removeCallbacks(longPress);
                if (state == DRAG) button(LEFT, false);
                state = NONE;
                break;
        }
        lastX = x;
        lastY = y;
        return true;
    }

    private void touchMove(MotionEvent e, float x, float y) {
        float dx = x - lastX, dy = y - lastY;
        boolean moved = Math.hypot(x - startX, y - startY) > slop;
        if ((state == WAIT || state == HELD) && moved) {
            removeCallbacks(longPress);
            if (state == HELD || tapDrag) {
                if (!touchpad) moveToView(startX, startY);
                button(LEFT, true);
                state = DRAG;
            } else state = touchpad ? POINTER : zoom > 1 || covered > 0 ? PAN : SCROLL;
            if (state == SCROLL) moveToView(startX, startY);
        }
        if (state == TWO) {
            if (Math.abs(span(e) - startSpan) > 1.5f * slop) state = PINCH;
            else if (moved) state = SCROLL;
        }
        switch (state) {
            case DRAG:
            case POINTER:
                if (touchpad) {
                    // Slow movements are precise, quick ones reach across the screen.
                    float speed = (float) Math.hypot(dx, dy) / getResources().getDisplayMetrics().density;
                    float f = (0.9f + Math.min(1.6f, speed / 9)) / scale();
                    moveTo(px + dx * f, py + dy * f);
                    showPointer();
                } else moveToView(x, y);
                break;
            case PAN:
                offX += dx;
                offY += dy;
                clamp();
                break;
            case SCROLL:
                scrollBy(dx, dy);
                break;
            case PINCH:
                offX += dx;
                offY += dy;
                float s = span(e);
                if (lastSpan > 0 && s > 0) zoomBy(s / lastSpan, x, y);
                lastSpan = s;
                break;
        }
    }

    // ---- a real mouse or touchpad ----

    private int pressed;

    private boolean onMouse(MotionEvent e) {
        if (!mouseInUse) { mouseInUse = true; invalidate(); }
        moveToView(e.getX(), e.getY());
        int now = e.getActionMasked() == MotionEvent.ACTION_CANCEL ? 0 : e.getButtonState();
        int[][] map = {{MotionEvent.BUTTON_PRIMARY, LEFT}, {MotionEvent.BUTTON_SECONDARY, RIGHT}, {MotionEvent.BUTTON_TERTIARY, MIDDLE}};
        for (int[] b : map) if (((now ^ pressed) & b[0]) != 0) button(b[1], (now & b[0]) != 0);
        pressed = now;
        if (e.getActionMasked() == MotionEvent.ACTION_SCROLL) {
            wheel(WHEEL, Math.round(e.getAxisValue(MotionEvent.AXIS_VSCROLL) * 120));
            wheel(HWHEEL, Math.round(e.getAxisValue(MotionEvent.AXIS_HSCROLL) * 120));
        }
        return true;
    }

    @Override
    public boolean onGenericMotionEvent(MotionEvent e) {
        return desktop != null && e.isFromSource(InputDevice.SOURCE_MOUSE) ? onMouse(e) : super.onGenericMotionEvent(e);
    }

    @Override
    public boolean onHoverEvent(MotionEvent e) {
        return desktop != null && e.isFromSource(InputDevice.SOURCE_MOUSE) ? onMouse(e) : super.onHoverEvent(e);
    }

    // ---- keyboards ----

    @Override
    public boolean onCheckIsTextEditor() { return true; }

    // Text from the on-screen keyboard is sent as characters, so every language and emoji works
    // whatever keyboard layout the PC has. Keyboards that preview a word before finishing it are
    // followed by correcting what was already typed.
    @Override
    public InputConnection onCreateInputConnection(EditorInfo info) {
        info.inputType = InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS;
        info.imeOptions = EditorInfo.IME_ACTION_NONE | EditorInfo.IME_FLAG_NO_EXTRACT_UI | EditorInfo.IME_FLAG_NO_FULLSCREEN | EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING;
        return new BaseInputConnection(this, false) {
            private String preview = "";

            private void replace(String s) {
                int same = 0;
                while (same < s.length() && same < preview.length() && s.charAt(same) == preview.charAt(same)) same++;
                if (same > 0 && Character.isHighSurrogate(s.charAt(same - 1))) same--;
                for (int i = preview.codePointCount(same, preview.length()); i > 0; i--) tap(0x08);
                type(s.substring(same));
                preview = s;
            }

            @Override
            public boolean setComposingText(CharSequence t, int pos) { replace(t.toString()); return true; }

            @Override
            public boolean commitText(CharSequence t, int pos) {
                replace(t.toString());
                preview = "";
                return true;
            }

            @Override
            public boolean finishComposingText() { preview = ""; return true; }

            @Override
            public boolean deleteSurroundingText(int before, int after) {
                for (int i = 0; i < Math.min(before, 200); i++) tap(0x08);
                for (int i = 0; i < Math.min(after, 200); i++) tap(0x2E | EXT);
                return true;
            }

            @Override
            public boolean performEditorAction(int action) { tap(0x0D); return true; }
        };
    }

    void tap(int vk) {
        out.key(vk, true);
        out.key(vk, false);
        if (modifiers != 0) out.modifiersUsed();
    }

    private void type(String s) {
        for (char c : s.toCharArray()) {
            if (c == '\n') tap(0x0D);
            else if (c == '\t') tap(0x09);
            else if ((modifiers != 0 || !out.takesUnicode()) && c < 128 && typeAsKeys(c)) {
                if (modifiers != 0) out.modifiersUsed();
            } else if (out.takesUnicode()) {
                out.unicode(c, true);
                out.unicode(c, false);
            }
        }
    }

    // With Ctrl, Alt or Win held a letter must be its key, not a character.
    private boolean typeAsKeys(char c) {
        KeyEvent[] ev = KeyCharacterMap.load(KeyCharacterMap.VIRTUAL_KEYBOARD).getEvents(new char[]{c});
        if (ev == null) return false;
        for (KeyEvent e : ev) if (vk(e.getKeyCode()) == 0) return false;
        for (KeyEvent e : ev) out.key(vk(e.getKeyCode()), e.getAction() == KeyEvent.ACTION_DOWN);
        return true;
    }

    @Override
    public boolean onKeyDown(int code, KeyEvent e) { return hardKey(code, e, true) || super.onKeyDown(code, e); }

    @Override
    public boolean onKeyUp(int code, KeyEvent e) { return hardKey(code, e, false) || super.onKeyUp(code, e); }

    private boolean hardKey(int code, KeyEvent e, boolean down) {
        if (desktop == null) return false;
        if (code == KeyEvent.KEYCODE_BACK && !e.isFromSource(InputDevice.SOURCE_MOUSE)) return false;
        if (code == KeyEvent.KEYCODE_BACK) return true; // Android's stand-in for the right button
        int vk = vk(code);
        if (vk != 0) {
            out.key(vk, down);
            if (!down && modifiers != 0) out.modifiersUsed();
            return true;
        }
        int c = e.getUnicodeChar();
        if (c <= 0 || c > 0xFFFF || !out.takesUnicode() || (c & KeyCharacterMap.COMBINING_ACCENT) != 0) return false;
        out.unicode((char) c, down);
        return true;
    }

    // Android key codes to Windows virtual keys.
    static int vk(int k) {
        if (k >= KeyEvent.KEYCODE_A && k <= KeyEvent.KEYCODE_Z) return 'A' + k - KeyEvent.KEYCODE_A;
        if (k >= KeyEvent.KEYCODE_0 && k <= KeyEvent.KEYCODE_9) return '0' + k - KeyEvent.KEYCODE_0;
        if (k >= KeyEvent.KEYCODE_F1 && k <= KeyEvent.KEYCODE_F12) return 0x70 + k - KeyEvent.KEYCODE_F1;
        if (k >= KeyEvent.KEYCODE_NUMPAD_0 && k <= KeyEvent.KEYCODE_NUMPAD_9) return 0x60 + k - KeyEvent.KEYCODE_NUMPAD_0;
        switch (k) {
            case KeyEvent.KEYCODE_ENTER: return 0x0D;
            case KeyEvent.KEYCODE_NUMPAD_ENTER: return 0x0D | EXT;
            case KeyEvent.KEYCODE_DEL: return 0x08;
            case KeyEvent.KEYCODE_FORWARD_DEL: return 0x2E | EXT;
            case KeyEvent.KEYCODE_TAB: return 0x09;
            case KeyEvent.KEYCODE_SPACE: return 0x20;
            case KeyEvent.KEYCODE_ESCAPE: return 0x1B;
            case KeyEvent.KEYCODE_SHIFT_LEFT: return 0xA0;
            case KeyEvent.KEYCODE_SHIFT_RIGHT: return 0xA1;
            case KeyEvent.KEYCODE_CTRL_LEFT: return 0xA2;
            case KeyEvent.KEYCODE_CTRL_RIGHT: return 0xA3 | EXT;
            case KeyEvent.KEYCODE_ALT_LEFT: return 0xA4;
            case KeyEvent.KEYCODE_ALT_RIGHT: return 0xA5 | EXT;
            case KeyEvent.KEYCODE_META_LEFT: return 0x5B | EXT;
            case KeyEvent.KEYCODE_META_RIGHT: return 0x5C | EXT;
            case KeyEvent.KEYCODE_MENU: return 0x5D | EXT;
            case KeyEvent.KEYCODE_CAPS_LOCK: return 0x14;
            case KeyEvent.KEYCODE_NUM_LOCK: return 0x90;
            case KeyEvent.KEYCODE_SCROLL_LOCK: return 0x91;
            case KeyEvent.KEYCODE_SYSRQ: return 0x2C | EXT;
            case KeyEvent.KEYCODE_INSERT: return 0x2D | EXT;
            case KeyEvent.KEYCODE_MOVE_HOME: return 0x24 | EXT;
            case KeyEvent.KEYCODE_MOVE_END: return 0x23 | EXT;
            case KeyEvent.KEYCODE_PAGE_UP: return 0x21 | EXT;
            case KeyEvent.KEYCODE_PAGE_DOWN: return 0x22 | EXT;
            case KeyEvent.KEYCODE_DPAD_LEFT: return 0x25 | EXT;
            case KeyEvent.KEYCODE_DPAD_UP: return 0x26 | EXT;
            case KeyEvent.KEYCODE_DPAD_RIGHT: return 0x27 | EXT;
            case KeyEvent.KEYCODE_DPAD_DOWN: return 0x28 | EXT;
            case KeyEvent.KEYCODE_COMMA: return 0xBC;
            case KeyEvent.KEYCODE_PERIOD: return 0xBE;
            case KeyEvent.KEYCODE_MINUS: return 0xBD;
            case KeyEvent.KEYCODE_EQUALS: return 0xBB;
            case KeyEvent.KEYCODE_SEMICOLON: return 0xBA;
            case KeyEvent.KEYCODE_SLASH: return 0xBF;
            case KeyEvent.KEYCODE_GRAVE: return 0xC0;
            case KeyEvent.KEYCODE_LEFT_BRACKET: return 0xDB;
            case KeyEvent.KEYCODE_BACKSLASH: return 0xDC;
            case KeyEvent.KEYCODE_RIGHT_BRACKET: return 0xDD;
            case KeyEvent.KEYCODE_APOSTROPHE: return 0xDE;
            case KeyEvent.KEYCODE_NUMPAD_MULTIPLY: return 0x6A;
            case KeyEvent.KEYCODE_NUMPAD_ADD: return 0x6B;
            case KeyEvent.KEYCODE_NUMPAD_SUBTRACT: return 0x6D;
            case KeyEvent.KEYCODE_NUMPAD_DOT: return 0x6E;
            case KeyEvent.KEYCODE_NUMPAD_DIVIDE: return 0x6F | EXT;
            default: return 0;
        }
    }
}
