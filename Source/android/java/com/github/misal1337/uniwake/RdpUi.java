package com.github.misal1337.uniwake;

// The Material 3 parts of the Remote Desktop screen, drawn the same on every make of phone: dialogs,
// outlined fields, menus and buttons, in the device's own colours. Always the dark scheme, since
// they lie over the black session screen.

import android.app.Activity;
import android.app.Dialog;
import android.content.Context;
import android.content.DialogInterface;
import android.content.res.ColorStateList;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.RippleDrawable;
import android.text.InputType;
import android.view.ContextThemeWrapper;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.view.WindowManager;
import android.view.inputmethod.EditorInfo;
import android.widget.ArrayAdapter;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ListPopupWindow;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.TextView;

import java.util.List;
import java.util.function.IntConsumer;

final class RdpUi {
    final Context c;
    final int surface, high, text, text2, outline, primary, onPrimary, tonal, onTonal, error;
    private final float density;

    RdpUi(Activity a) {
        c = new ContextThemeWrapper(a, android.R.style.Theme_Material_NoActionBar);
        density = a.getResources().getDisplayMetrics().density;
        surface = mix(a.getColor(android.R.color.system_neutral1_900), a.getColor(android.R.color.system_neutral1_800), .55f);
        high = mix(a.getColor(android.R.color.system_neutral1_800), a.getColor(android.R.color.system_neutral1_700), .25f);
        text = a.getColor(android.R.color.system_neutral1_100);
        text2 = a.getColor(android.R.color.system_neutral2_200);
        outline = a.getColor(android.R.color.system_neutral2_400);
        primary = a.getColor(android.R.color.system_accent1_200);
        onPrimary = a.getColor(android.R.color.system_accent1_800);
        tonal = a.getColor(android.R.color.system_accent2_700);
        onTonal = a.getColor(android.R.color.system_accent2_100);
        error = 0xFFFFB4AB;
    }

    static int mix(int a, int b, float t) {
        return Color.rgb(Math.round(Color.red(a) + (Color.red(b) - Color.red(a)) * t), Math.round(Color.green(a) + (Color.green(b) - Color.green(a)) * t),
                Math.round(Color.blue(a) + (Color.blue(b) - Color.blue(a)) * t));
    }

    static int alpha(int color, int a) { return (color & 0xFFFFFF) | a << 24; }

    int dp(float v) { return Math.round(v * density); }

    GradientDrawable round(int color, float radius) {
        GradientDrawable g = new GradientDrawable();
        g.setColor(color);
        g.setCornerRadius(dp(radius));
        return g;
    }

    // A pressable background; colour 0 shows only the ripple.
    RippleDrawable press(int color, int ink, float radius) {
        return new RippleDrawable(ColorStateList.valueOf(alpha(ink, 0x33)), color == 0 ? null : round(color, radius), round(Color.WHITE, radius));
    }

    TextView label(String s, float size, int color) {
        TextView t = new TextView(c);
        t.setText(s);
        t.setTextSize(size);
        t.setTextColor(color);
        return t;
    }

    ImageView icon(int res, int color) {
        ImageView i = new ImageView(c);
        i.setImageResource(res);
        i.setImageTintList(ColorStateList.valueOf(color));
        return i;
    }

    TextView button(String s, int back, int ink) {
        TextView t = label(s, 14, ink);
        t.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
        t.setGravity(Gravity.CENTER);
        t.setSingleLine();
        t.setMinHeight(dp(40));
        t.setPadding(dp(back == 0 ? 14 : 24), 0, dp(back == 0 ? 14 : 24), 0);
        t.setBackground(press(back, ink, 20));
        t.setClickable(true);
        t.setFocusable(true);
        return t;
    }

    ProgressBar busy() {
        ProgressBar b = new ProgressBar(c);
        b.setIndeterminateTintList(ColorStateList.valueOf(primary));
        return b;
    }

    CheckBox check(String s, boolean on) {
        CheckBox b = new CheckBox(c);
        b.setText(s);
        b.setTextSize(16);
        b.setTextColor(text);
        b.setButtonTintList(new ColorStateList(new int[][]{{android.R.attr.state_checked}, {}}, new int[]{primary, text2}));
        b.setPadding(dp(8), 0, 0, 0);
        b.setMinHeight(dp(48));
        b.setChecked(on);
        return b;
    }

    // An outlined box with its label set into the top edge.
    private FrameLayout outlined(String name, View inside, View end) {
        FrameLayout f = new FrameLayout(c);
        GradientDrawable g = new GradientDrawable();
        g.setCornerRadius(dp(4));
        g.setStroke(dp(1), outline);
        TextView l = label(name, 12, text2);
        l.setPadding(dp(4), 0, dp(4), 0);
        l.setBackgroundColor(high);
        inside.setBackground(g);
        FrameLayout.LayoutParams p = new FrameLayout.LayoutParams(-1, dp(56));
        p.topMargin = dp(8);
        f.addView(inside, p);
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(-2, -2);
        lp.leftMargin = dp(12);
        f.addView(l, lp);
        if (end != null) {
            FrameLayout.LayoutParams e = new FrameLayout.LayoutParams(dp(48), dp(48), Gravity.END);
            e.topMargin = dp(12);
            e.rightMargin = dp(4);
            f.addView(end, e);
        }
        inside.setOnFocusChangeListener((v, on) -> {
            g.setStroke(dp(on ? 2 : 1), on ? primary : outline);
            l.setTextColor(on ? primary : text2);
        });
        LinearLayout.LayoutParams m = new LinearLayout.LayoutParams(-1, -2);
        m.topMargin = dp(12);
        f.setLayoutParams(m);
        return f;
    }

    EditText edit(LinearLayout to, String name, String value, boolean password) {
        EditText e = new EditText(c);
        e.setContentDescription(name);
        e.setSingleLine();
        e.setInputType(InputType.TYPE_CLASS_TEXT | (password ? InputType.TYPE_TEXT_VARIATION_PASSWORD : InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS));
        e.setImeOptions((password ? EditorInfo.IME_ACTION_DONE : EditorInfo.IME_ACTION_NEXT) | EditorInfo.IME_FLAG_NO_EXTRACT_UI); // no full-page editor in landscape
        e.setText(value);
        e.setTextSize(16);
        e.setTextColor(text);
        e.setHighlightColor(alpha(primary, 0x55));
        if (android.os.Build.VERSION.SDK_INT >= 29) {
            GradientDrawable cur = round(primary, 1);
            cur.setSize(dp(2), dp(20));
            e.setTextCursorDrawable(cur);
        }
        ImageView eye = null;
        if (password) {
            ImageView i = eye = icon(R.drawable.ic_eye, text2);
            i.setScaleType(ImageView.ScaleType.CENTER);
            i.setBackground(press(0, text, 24));
            i.setContentDescription("Show the password");
            i.setOnClickListener(v -> {
                boolean hidden = (e.getInputType() & InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD) != InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD;
                int at = e.getSelectionEnd();
                e.setInputType(InputType.TYPE_CLASS_TEXT | (hidden ? InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD : InputType.TYPE_TEXT_VARIATION_PASSWORD));
                e.setTypeface(Typeface.DEFAULT);
                e.setSelection(at);
                i.setImageResource(hidden ? R.drawable.ic_eye_off : R.drawable.ic_eye);
                i.setContentDescription(hidden ? "Hide the password" : "Show the password");
            });
        }
        to.addView(outlined(name, e, eye));
        e.setPadding(dp(16), 0, dp(password ? 56 : 16), 0);
        return e;
    }

    // An outlined field that opens a menu; picked gets the new position.
    void choice(LinearLayout to, String name, List<String> items, int selected, IntConsumer picked) {
        TextView t = label(items.get(selected), 16, text);
        t.setGravity(Gravity.CENTER_VERTICAL);
        t.setSingleLine();
        ImageView arrow = icon(R.drawable.ic_more, text2);
        arrow.setScaleType(ImageView.ScaleType.CENTER);
        FrameLayout f = outlined(name, t, arrow);
        t.setPadding(dp(16), 0, dp(52), 0);
        t.setClickable(true);
        t.setFocusable(true);
        t.setForeground(press(0, text, 4));
        int[] now = {selected};
        t.setOnClickListener(v -> {
            ListPopupWindow p = new ListPopupWindow(c);
            p.setAnchorView(t);
            p.setModal(true);
            GradientDrawable back = round(mix(high, Color.WHITE, .06f), 8);
            p.setBackgroundDrawable(back);
            p.setListSelector(new ColorDrawable(Color.TRANSPARENT));
            p.setVerticalOffset(dp(4));
            p.setWidth(t.getWidth());
            if (items.size() > 6) p.setHeight(dp(48 * 6 + 24));
            p.setAdapter(new ArrayAdapter<String>(c, 0, items) {
                @Override
                public View getView(int i, View old, ViewGroup parent) {
                    TextView r = label(items.get(i), 16, i == now[0] ? onTonal : text);
                    r.setGravity(Gravity.CENTER_VERTICAL);
                    r.setPadding(dp(16), 0, dp(16), 0);
                    r.setMinHeight(dp(48));
                    if (i == now[0]) r.setBackgroundColor(tonal);
                    return r;
                }
            });
            p.setOnItemClickListener((l, row, i, id) -> {
                now[0] = i;
                t.setText(items.get(i));
                picked.accept(i);
                p.dismiss();
            });
            p.show();
            p.getListView().setDivider(null);
            p.getListView().setSelection(now[0]);
        });
        to.addView(f);
    }

    LinearLayout column() {
        LinearLayout l = new LinearLayout(c);
        l.setOrientation(LinearLayout.VERTICAL);
        return l;
    }

    // A dialog built like AlertDialog's, with the same button calls.
    final class Box {
        private final Dialog d = new Dialog(c, android.R.style.Theme_Material_Dialog_NoActionBar);
        private final LinearLayout card = column(), body = column(), row = new LinearLayout(c);
        private TextView neutral, negative, positive;
        private Runnable dismissed;

        Box(int iconRes, String title) {
            card.setBackground(round(high, 28));
            card.setPadding(0, dp(24), 0, dp(20));
            ImageView i = icon(iconRes, primary);
            LinearLayout.LayoutParams ip = new LinearLayout.LayoutParams(dp(28), dp(28));
            ip.gravity = Gravity.CENTER_HORIZONTAL;
            LinearLayout all = column(); // the title scrolls too: in landscape the keyboard leaves little room
            all.addView(i, ip);
            TextView t = label(title, 24, text);
            t.setGravity(Gravity.CENTER);
            t.setPadding(dp(24), dp(14), dp(24), dp(12));
            all.addView(t);
            all.addView(body);
            body.setPadding(dp(24), 0, dp(24), dp(4));
            ScrollView s = new ScrollView(c);
            s.addView(all);
            s.setDefaultFocusHighlightEnabled(false);
            card.addView(s, new LinearLayout.LayoutParams(-1, 0, 1));
            row.setGravity(Gravity.END | Gravity.CENTER_VERTICAL);
            row.setPadding(dp(16), dp(16), dp(24), 0);
            card.addView(row);
        }

        LinearLayout body() { return body; }

        Box message(String s) {
            TextView t = label(s, 14, text2);
            t.setLineSpacing(dp(3), 1);
            body.addView(t);
            return this;
        }

        // Technical details, set apart in their own box.
        Box details(String s) {
            TextView t = label(s, 12, text2);
            t.setTypeface(Typeface.MONOSPACE);
            t.setTextIsSelectable(true);
            t.setLineSpacing(dp(2), 1);
            t.setPadding(dp(14), dp(12), dp(14), dp(12));
            t.setBackground(round(surface, 12));
            LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(-1, -2);
            p.topMargin = dp(16);
            body.addView(t, p);
            return this;
        }

        private TextView act(TextView b, Runnable r) {
            b.setOnClickListener(v -> {
                if (r != null) r.run();
                d.dismiss();
            });
            return b;
        }

        Box positive(String s, Runnable r) { positive = act(button(s, primary, onPrimary), r); return this; }

        Box negative(String s, Runnable r) { negative = act(button(s, 0, primary), r); return this; }

        Box neutral(String s, Runnable r) { neutral = act(button(s, 0, primary), r); return this; }

        // The keyboard's Done key does what the main button does.
        boolean press() { return positive.performClick(); }

        Box onCancel(Runnable r) { d.setOnCancelListener((DialogInterface x) -> r.run()); return this; }

        Box onDismiss(Runnable r) { dismissed = r; return this; }

        // closed runs when the dialog is gone, however that came about.
        Dialog show(Runnable closed) {
            d.setOnDismissListener((DialogInterface x) -> {
                if (dismissed != null) dismissed.run();
                closed.run();
            });
            for (TextView b : new TextView[]{negative, neutral, positive}) {
                if (b == null) continue;
                LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(-2, dp(40));
                if (row.getChildCount() > 0) p.leftMargin = dp(8);
                row.addView(b, p);
            }
            d.setContentView(card);
            d.setCanceledOnTouchOutside(false);
            Window w = d.getWindow();
            w.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            w.setDimAmount(.6f);
            w.addFlags(WindowManager.LayoutParams.FLAG_DIM_BEHIND);
            w.setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
            int screen = c.getResources().getDisplayMetrics().widthPixels;
            w.setLayout(Math.min(screen - dp(40), dp(420)), -2);
            d.show();
            return d;
        }
    }
}
