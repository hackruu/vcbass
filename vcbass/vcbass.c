/* vcbass.c — VC Bass EQ: lightweight 3-band biquad bass EQ with feed-forward
 * peak limiter and a text-file control plane, for a Cortex-A35 (RK3308)
 * speaker using PulseAudio's module-ladspa-sink. See SPEC-VCBASS.
 *
 * Pure C11 + libc/libm only. No threads, no sockets, no malloc in run().
 * Every 4096 samples (~85 ms @48k) run() re-reads a small key=value file
 * (default /tmp/vcbass.ctl, override with -DVCBASS_CTL='"..."'); values in
 * the file override the LADSPA control ports, absent keys fall back to them.
 * All parameter changes are smoothed (30 ms one-pole on the effective dB
 * values, click-free crossfade on the wet/dry enable ramp).
 *
 * Also ctl-only (no LADSPA port, see SPEC-VCBASS-FREQ): f_low, f_mid,
 * f_high — the three band center frequencies in Hz, applied at the next
 * poll; biquad coefficients rebuild when the design frequency changes.
 */

#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "ladspa.h"

#ifndef M_PI
#define M_PI 3.14159265358979323846
#endif

#ifndef VCBASS_CTL
#define VCBASS_CTL "/tmp/vcbass.ctl"
#endif

#define POLL_INTERVAL 4096u /* samples between control-file reads */
#define CTL_BUF 512u        /* line buffer for the (tiny) control file */

#define COEF_REBUILD_THRESHOLD 0.01 /* dB */

enum {
    PORT_IN_L = 0,
    PORT_IN_R = 1,
    PORT_OUT_L = 2,
    PORT_OUT_R = 3,
    PORT_BASS = 4,
    PORT_LOWMID = 5,
    PORT_TREBLE = 6,
    PORT_CEILING = 7,
    PORT_ENABLE = 8,
    PORT_COUNT = 9
};

/* Section kinds for design_section(). */
enum { KIND_LOW_SHELF = 0, KIND_PEAKING = 1, KIND_HIGH_SHELF = 2 };

/* Control keys in the ctl file, in target-index order. Indices 0..4 map
 * to the LADSPA control ports; 5..7 (f_low/f_mid/f_high, SPEC-VCBASS-FREQ)
 * are ctl-only — they never appear on the descriptor. */
#define CTL_KEY_COUNT 8
#define CTL_PORT_KEYS 5 /* keys backed by a LADSPA control port */
static const char *const ctl_keys[CTL_KEY_COUNT] =
    { "bass", "mid", "treble", "limit", "enable",
      "f_low", "f_mid", "f_high" };
/* Bounds per target (indices 0..4 match the LADSPA port hints; 5..7 are
 * the Hz bounds from SPEC-VCBASS-FREQ). */
static const double ctl_lo[CTL_KEY_COUNT] = { -12.0, -12.0, -12.0, -12.0, 0.0,
                                              30.0, 150.0, 2000.0 };
static const double ctl_hi[CTL_KEY_COUNT] = { 12.0, 6.0, 12.0, 0.0, 1.0,
                                              300.0, 1000.0, 16000.0 };
/* Fallback when a key has no override and no (connected) port: the dB/
 * enable keys keep the historic 0.0, the ctl-only frequencies get their
 * spec defaults. */
static const double ctl_default_hz[3] = { 90.0, 280.0, 8000.0 };

/* ------------------------------------------------------------------ */
/* Biquad (normalized, Direct Form I)                                   */
/* ------------------------------------------------------------------ */

typedef struct {
    double b0, b1, b2, a1, a2; /* coefficients, normalized by a0 */
    double x1, x2, y1, y2;     /* DF1 state, reset in activate()  */
    double design_db;          /* gain dB the coefficients were last
                                * computed for (NaN sentinel forces a
                                * rebuild even for a 0 dB design)   */
    double design_hz;          /* center frequency the coefficients were
                                * last computed for (NaN sentinel as
                                * above; SPEC-VCBASS-FREQ)            */
} Biquad;

static void biquad_reset(Biquad *q)
{
    q->x1 = q->x2 = q->y1 = q->y2 = 0.0;
    q->design_db = NAN;
    q->design_hz = NAN;
}

static double clampd(double v, double lo, double hi)
{
    return v < lo ? lo : (v > hi ? hi : v);
}

/* Design one RBJ section per SPEC-VCBASS, normalized by a0. */
static void design_section(Biquad *q, double gain_db, int kind,
                           double f0, double sample_rate, double s_or_q)
{
    double A = pow(10.0, gain_db / 40.0);
    /* Nyquist guard (SPEC-VCBASS-FREQ): keep w0 well below pi whatever
     * center the ctl file asked for. sample_rate is already clamped to
     * >= 8000 in instantiate(), and the ctl bounds cap f_high at 16 kHz,
     * so this only bites at unusual sample rates. */
    double fc = f0;
    if (fc > 0.45 * sample_rate)
        fc = 0.45 * sample_rate;
    else if (fc < 1.0)
        fc = 1.0;
    double w0 = 2.0 * M_PI * fc / sample_rate;
    double cw = cos(w0);
    double sw = sin(w0);
    double alpha, b0, b1, b2, a0, a1, a2;

    if (kind == KIND_PEAKING) {
        double Q = s_or_q;
        alpha = (sw / 2.0) / Q;
        b0 = 1.0 + alpha * A;
        b1 = -2.0 * cw;
        b2 = 1.0 - alpha * A;
        a0 = 1.0 + alpha / A;
        a1 = -2.0 * cw;
        a2 = 1.0 - alpha / A;
    } else if (kind == KIND_LOW_SHELF) {
        double S = s_or_q;
        alpha = (sw / 2.0) * sqrt((A + 1.0 / A) * (1.0 / S - 1.0) + 2.0);
        b0 = A * ((A + 1.0) - (A - 1.0) * cw + 2.0 * sqrt(A) * alpha);
        b1 = 2.0 * A * ((A - 1.0) - (A + 1.0) * cw);
        b2 = A * ((A + 1.0) - (A - 1.0) * cw - 2.0 * sqrt(A) * alpha);
        a0 = (A + 1.0) + (A - 1.0) * cw + 2.0 * sqrt(A) * alpha;
        a1 = -2.0 * ((A - 1.0) + (A + 1.0) * cw);
        a2 = (A + 1.0) + (A - 1.0) * cw - 2.0 * sqrt(A) * alpha;
    } else { /* KIND_HIGH_SHELF */
        double S = s_or_q;
        alpha = (sw / 2.0) * sqrt((A + 1.0 / A) * (1.0 / S - 1.0) + 2.0);
        b0 = A * ((A + 1.0) + (A - 1.0) * cw + 2.0 * sqrt(A) * alpha);
        b1 = -2.0 * A * ((A - 1.0) + (A + 1.0) * cw);
        b2 = A * ((A + 1.0) + (A - 1.0) * cw - 2.0 * sqrt(A) * alpha);
        a0 = (A + 1.0) - (A - 1.0) * cw + 2.0 * sqrt(A) * alpha;
        a1 = 2.0 * ((A - 1.0) - (A + 1.0) * cw);
        a2 = (A + 1.0) - (A - 1.0) * cw - 2.0 * sqrt(A) * alpha;
    }

    q->b0 = b0 / a0;
    q->b1 = b1 / a0;
    q->b2 = b2 / a0;
    q->a1 = a1 / a0;
    q->a2 = a2 / a0;
    q->design_db = gain_db;
    /* Record the requested center (not the Nyquist-clamped one) so the
     * section_follow condition stays stable and never rebuilds per
     * sample at a capped frequency. */
    q->design_hz = f0;
}

/* Direct Form I, one sample. */
static double biquad_run(Biquad *q, double x)
{
    double y = q->b0 * x + q->b1 * q->x1 + q->b2 * q->x2
               - q->a1 * q->y1 - q->a2 * q->y2;
    q->x2 = q->x1;
    q->x1 = x;
    q->y2 = q->y1;
    q->y1 = y;
    return y;
}

/* ------------------------------------------------------------------ */
/* Plugin instance                                                      */
/* ------------------------------------------------------------------ */

typedef struct {
    unsigned long sample_rate;
    const LADSPA_Data *in_l;
    const LADSPA_Data *in_r;
    LADSPA_Data *out_l;
    LADSPA_Data *out_r;
    const LADSPA_Data *ctl[CTL_KEY_COUNT]; /* Bass, LowMid, Treble,
                                            * Ceiling, Enable (only the
                                            * first CTL_PORT_KEYS slots
                                            * are ever connected; the
                                            * ctl-only f_* keys have no
                                            * port) */

    /* Stereo copies of each section (coefficients identical, states
     * independent) so the channels never lose track of each other when
     * the effective values change mid-block. The centers come from the
     * ctl file (defaults 90 / 280 / 8000 Hz), not from ports. */
    Biquad low_shelf[2];  /* f_low Hz,  S = 1.0, gain = Bass dB    */
    Biquad lowmid_pk[2];  /* f_mid Hz,  Q = 0.9, gain = LowMid dB  */
    Biquad high_shelf[2]; /* f_high Hz, S = 1.0, gain = Treble dB  */

    /* smoothed "effective" parameter values (dB; enable is 0..1 linear) */
    double eff_bass, eff_mid, eff_treble, eff_ceiling, eff_enable;

    /* per-channel limiter state (independent left/right) */
    double env[2], g_sm[2];

    /* control-file polling */
    unsigned long poll_ctr; /* samples since the last read */
    double tgt[CTL_KEY_COUNT]; /* merged targets: ports, then overrides;
                                * indices 5..7 are the ctl-only center
                                * frequencies in Hz (no smoothing) */
    /* Persistent per-key ctl-file overrides: a key whose last parse
     * succeeded keeps that value until a later successful parse of the
     * same key replaces it; a garbage/missing line never clears it. */
    double override_val[CTL_KEY_COUNT];
    unsigned char override_set[CTL_KEY_COUNT];
    int first;                 /* 1 until effective values snap to targets */

    /* precomputed smoothing / envelope coefficients */
    double k_db,  /* ~30 ms one-pole: effective dB values and wet/dry enable */
           k_g,   /* ~100 ms one-pole: limiter gain recovery               */
           coef_r; /* ~200 ms envelope release (attack is instant via max)  */
} VCBass;

/* ------------------------------------------------------------------ */
/* Control file                                                         */
/* ------------------------------------------------------------------ */

/* Parse a decimal number covering exactly the token [tok, tok+len).
 * Rejects empty tokens, trailing garbage, NaN and Inf. Returns 1 on
 * success; on failure the caller keeps the previous value. */
static int parse_num(const char *tok, size_t len, double *out)
{
    char buf[40];
    char *end;
    double v;

    if (len == 0 || len >= sizeof(buf))
        return 0;
    memcpy(buf, tok, len);
    buf[len] = '\0';
    v = strtod(buf, &end);
    if (end != buf + len || !(v == v) || v > 1e31 || v < -1e31)
        return 0;
    *out = v;
    return 1;
}

/* Apply one "key=value" line (CR- and whitespace-tolerant). Unknown keys,
 * comments and malformed lines are ignored silently — a bad line never
 * disturbs the previously good values. */
static void ctl_apply_line(const char *line, size_t len, VCBass *inst)
{
    size_t i, j;
    double v;

    while (len && (line[0] == ' ' || line[0] == '\t')) {
        line++;
        len--;
    }
    while (len && (line[len - 1] == ' ' || line[len - 1] == '\t' ||
                   line[len - 1] == '\r' || line[len - 1] == '\n'))
        len--;
    if (len == 0 || line[0] == '#')
        return;

    for (i = 0; i < len && line[i] != '='; i++)
        ;
    if (i == len)
        return; /* no '=' — partial or garbage line, keep previous values */

    for (int k = 0; k < CTL_KEY_COUNT; k++) {
        size_t klen = strlen(ctl_keys[k]);
        if (i == klen && memcmp(line, ctl_keys[k], klen) == 0) {
            j = i + 1;
            while (j < len && (line[j] == ' ' || line[j] == '\t'))
                j++;
            if (parse_num(line + j, len - j, &v)) {
                inst->override_set[k] = 1;
                inst->override_val[k] = clampd(v, ctl_lo[k], ctl_hi[k]);
            }
            return;
        }
    }
    /* unknown key: ignore */
}

/* Read the control file line by line — fgets only (glibc 2.33 target:
 * scanf/fscanf/sscanf/atoi/atof are forbidden; values go through strtod
 * inside ctl_apply_line/parse_num). */
static void ctl_poll(VCBass *inst)
{
    FILE *f = fopen(VCBASS_CTL, "r");
    char buf[CTL_BUF];

    if (!f)
        return; /* failed fopen: keep previous values */
    while (fgets(buf, (int)sizeof(buf), f))
        ctl_apply_line(buf, strlen(buf), inst);
    fclose(f);
}

/* ------------------------------------------------------------------ */
/* LADSPA plumbing                                                      */
/* ------------------------------------------------------------------ */

static const LADSPA_PortDescriptor vcbass_port_descriptors[PORT_COUNT] = {
    LADSPA_PORT_INPUT | LADSPA_PORT_AUDIO,   /* 0 In L  */
    LADSPA_PORT_INPUT | LADSPA_PORT_AUDIO,   /* 1 In R  */
    LADSPA_PORT_OUTPUT | LADSPA_PORT_AUDIO,  /* 2 Out L */
    LADSPA_PORT_OUTPUT | LADSPA_PORT_AUDIO,  /* 3 Out R */
    LADSPA_PORT_INPUT | LADSPA_PORT_CONTROL, /* 4 Bass   */
    LADSPA_PORT_INPUT | LADSPA_PORT_CONTROL, /* 5 LowMid */
    LADSPA_PORT_INPUT | LADSPA_PORT_CONTROL, /* 6 Treble */
    LADSPA_PORT_INPUT | LADSPA_PORT_CONTROL, /* 7 Ceiling */
    LADSPA_PORT_INPUT | LADSPA_PORT_CONTROL  /* 8 Enable  */
};

static const char *const vcbass_port_names[PORT_COUNT] = {
    "In L", "In R", "Out L", "Out R",
    "Bass (dB)", "LowMid (dB)", "Treble (dB)", "Ceiling (dB)", "Enable"
};

#define BOUNDS (LADSPA_HINT_BOUNDED_BELOW | LADSPA_HINT_BOUNDED_ABOVE)

static const LADSPA_PortRangeHint vcbass_port_range_hints[PORT_COUNT] = {
    { BOUNDS, -1e38f, 1e38f },                               /* In L     */
    { BOUNDS, -1e38f, 1e38f },                               /* In R     */
    { BOUNDS, -1e38f, 1e38f },                               /* Out L    */
    { BOUNDS, -1e38f, 1e38f },                               /* Out R    */
    { BOUNDS | LADSPA_HINT_DEFAULT_0, -12.0f, 12.0f },    /* Bass     */
    { BOUNDS | LADSPA_HINT_DEFAULT_0, -12.0f, 6.0f },     /* LowMid   */
    { BOUNDS | LADSPA_HINT_DEFAULT_0, -12.0f, 12.0f },    /* Treble   */
    /* Ceiling default is -0.3 dB by contract; the nearest encodable
       default hint is DEFAULT_MAXIMUM (0 dB), close to -0.3. */
    { BOUNDS | LADSPA_HINT_DEFAULT_MAXIMUM, -12.0f, 0.0f },  /* Ceiling  */
    { BOUNDS | LADSPA_HINT_DEFAULT_1, 0.0f, 1.0f }           /* Enable   */
};

static LADSPA_Handle vcbass_instantiate(const LADSPA_Descriptor *desc,
                                        unsigned long sample_rate)
{
    VCBass *inst;

    (void)desc;
    if (sample_rate < 8000)
        sample_rate = 8000; /* defensive: keep w0 away from 0 */

    inst = (VCBass *)calloc(1, sizeof(VCBass));
    if (!inst)
        return NULL;

    inst->sample_rate = sample_rate;
    inst->poll_ctr = POLL_INTERVAL; /* read the control file on the very
                                     * first run() call */
    inst->first = 1;

    inst->k_db = 1.0 - exp(-1.0 / (0.03 * (double)sample_rate));
    inst->k_g = 1.0 - exp(-1.0 / (0.1 * (double)sample_rate));
    inst->coef_r = exp(-1.0 / (0.2 * (double)sample_rate));

    for (int ch = 0; ch < 2; ch++) {
        biquad_reset(&inst->low_shelf[ch]);
        biquad_reset(&inst->lowmid_pk[ch]);
        biquad_reset(&inst->high_shelf[ch]);
        inst->env[ch] = 0.0;
        inst->g_sm[ch] = 1.0;
    }
    return (LADSPA_Handle)inst;
}

static void vcbass_connect_port(LADSPA_Handle h, unsigned long port,
                                LADSPA_Data *loc)
{
    VCBass *inst = (VCBass *)h;

    switch (port) {
    case PORT_IN_L:    inst->in_l = loc; break;
    case PORT_IN_R:    inst->in_r = loc; break;
    case PORT_OUT_L:   inst->out_l = loc; break;
    case PORT_OUT_R:   inst->out_r = loc; break;
    case PORT_BASS:    inst->ctl[0] = loc; break;
    case PORT_LOWMID:  inst->ctl[1] = loc; break;
    case PORT_TREBLE:  inst->ctl[2] = loc; break;
    case PORT_CEILING: inst->ctl[3] = loc; break;
    case PORT_ENABLE:  inst->ctl[4] = loc; break;
    default: break;
    }
}

static void vcbass_activate(LADSPA_Handle h)
{
    VCBass *inst = (VCBass *)h;

    /* Reset all history-dependent state. The effective values are left
     * at 0 and snap to the live targets at the start of the next run(). */
    inst->first = 1;
    inst->poll_ctr = POLL_INTERVAL;
    for (int ch = 0; ch < 2; ch++) {
        biquad_reset(&inst->low_shelf[ch]);
        biquad_reset(&inst->lowmid_pk[ch]);
        biquad_reset(&inst->high_shelf[ch]);
        inst->env[ch] = 0.0;
        inst->g_sm[ch] = 1.0;
    }
}

static void vcbass_deactivate(LADSPA_Handle h)
{
    /* History is reset on activation as well; doing it here too keeps the
     * instance clean between activate cycles. */
    vcbass_activate(h);
}

static void vcbass_cleanup(LADSPA_Handle h)
{
    free((VCBass *)h);
}

/* Refresh inst->tgt[] from the LADSPA control ports (clamped to the
 * advertised bounds). The ctl-only frequency keys (indices >= CTL_PORT_KEYS)
 * have no port and fall back to their spec defaults. The control file
 * overrides these afterwards. */
static void targets_from_ports(VCBass *inst)
{
    for (int k = 0; k < CTL_KEY_COUNT; k++) {
        double def = k < CTL_PORT_KEYS ? 0.0 : ctl_default_hz[k - CTL_PORT_KEYS];
        double v = inst->ctl[k] ? (double)*inst->ctl[k] : def;
        inst->tgt[k] = clampd(v, ctl_lo[k], ctl_hi[k]);
    }
}

/* Recompute a section (both channel copies, so L/R coefficients stay
 * identical) when the design point moved: the effective value beyond the
 * threshold away from the design dB, or the center frequency changed at
 * all. The dB leg keeps the 0.01 dB threshold (exact != on the smoothed
 * value would rebuild per sample — forbidden; see DEVIATIONS); the Hz leg
 * compares exactly because frequencies are not smoothed and change only
 * at poll time, so at most one rebuild per poll per section, never per
 * sample. Filter state (x1/x2/y1/y2) is deliberately NOT reset: slow drags
 * stay click-free. Cheap; run per sample. */
static void section_follow(VCBass *inst, Biquad pair[2], int kind,
                           double f0, double s_or_q, double eff)
{
    if (!(fabs(eff - pair[0].design_db) <= COEF_REBUILD_THRESHOLD) ||
        pair[0].design_hz != f0) {
        design_section(&pair[0], eff, kind, f0,
                       (double)inst->sample_rate, s_or_q);
        design_section(&pair[1], eff, kind, f0,
                       (double)inst->sample_rate, s_or_q);
    }
}

static void vcbass_run(LADSPA_Handle h, unsigned long sample_count)
{
    VCBass *inst = (VCBass *)h;
    unsigned long i;
    double tgt_bass, tgt_mid, tgt_treble, tgt_ceil, tgt_en;
    double tgt_f_low, tgt_f_mid, tgt_f_high; /* Hz, applied directly */
    const double k_db = inst->k_db;

    if (sample_count == 0)
        return;

    /* --- start of run(): refresh the merged target only at poll time
     *     (every 4096 samples; the very first run() counts as a poll).
     *     Merged = clamped port values, with persistent per-key
     *     ctl-file overrides on top (a key's last successful parse wins
     *     and survives garbage lines and the key vanishing from the
     *     file entirely; absent keys with no override ever set keep the
     *     port values). BETWEEN polls the target stays untouched —
     *     re-reading the ports on every (e.g. 480-sample) block would
     *     clobber the file-applied values before the next poll. */
    inst->poll_ctr += sample_count;
    if (inst->first || inst->poll_ctr >= POLL_INTERVAL) {
        inst->poll_ctr = 0;
        targets_from_ports(inst);
        ctl_poll(inst);
        for (int k = 0; k < CTL_KEY_COUNT; k++)
            if (inst->override_set[k])
                inst->tgt[k] = inst->override_val[k];
    }
    tgt_bass = inst->tgt[0];
    tgt_mid = inst->tgt[1];
    tgt_treble = inst->tgt[2];
    tgt_ceil = inst->tgt[3];
    tgt_en = inst->tgt[4];
    /* Frequencies are applied directly (no smoothing) but only change at
     * poll time, so they are constant across this run() block. */
    tgt_f_low = inst->tgt[5];
    tgt_f_mid = inst->tgt[6];
    tgt_f_high = inst->tgt[7];

    if (inst->first) {
        /* No audible ramp-up on activation: snap to the current targets. */
        inst->first = 0;
        inst->eff_bass = tgt_bass;
        inst->eff_mid = tgt_mid;
        inst->eff_treble = tgt_treble;
        inst->eff_ceiling = tgt_ceil;
        inst->eff_enable = tgt_en;
    }

    for (i = 0; i < sample_count; i++) {
        double ceil_lin, e;
        int ch;

        /* --- smooth effective dB values toward targets (~30 ms) */
        inst->eff_bass += (tgt_bass - inst->eff_bass) * k_db;
        inst->eff_mid += (tgt_mid - inst->eff_mid) * k_db;
        inst->eff_treble += (tgt_treble - inst->eff_treble) * k_db;
        inst->eff_ceiling += (tgt_ceil - inst->eff_ceiling) * k_db;
        inst->eff_enable += (tgt_en - inst->eff_enable) * k_db;

        /* --- recompute biquad coefficients when the effective value
         *     moved more than the threshold or the center frequency
         *     changed (no coefficient jumps, no state reset) */
        section_follow(inst, inst->low_shelf, KIND_LOW_SHELF,
                       tgt_f_low, 1.0, inst->eff_bass);
        section_follow(inst, inst->lowmid_pk, KIND_PEAKING,
                       tgt_f_mid, 0.9, inst->eff_mid);
        section_follow(inst, inst->high_shelf, KIND_HIGH_SHELF,
                       tgt_f_high, 1.0, inst->eff_treble);

        /* 1e-6 linear margin below the nominal ceiling absorbs float
         * slack so |out| stays strictly under the ceiling. */
        ceil_lin = pow(10.0, inst->eff_ceiling / 20.0) * (1.0 - 1e-6);
        e = inst->eff_enable;

        for (ch = 0; ch < 2; ch++) {
            const LADSPA_Data *in_p = ch ? inst->in_r : inst->in_l;
            LADSPA_Data *out_p = ch ? inst->out_r : inst->out_l;
            double x, a, g, dry, wet;

            if (!in_p || !out_p)
                continue; /* ports not connected: nothing to do */

            /* Chain: low shelf -> low-mid peak -> high shelf -> limiter */
            x = (double)in_p[i];
            dry = x;
            x = biquad_run(&inst->low_shelf[ch], x);
            x = biquad_run(&inst->lowmid_pk[ch], x);
            x = biquad_run(&inst->high_shelf[ch], x);

            /* Feed-forward peak limiter, no lookahead:
             *   env attacks instantly (max), releases over ~200 ms;
             *   gain steps down instantly, recovers over ~100 ms.
             * Since env >= |x| and gain reduction is instant, every
             * output sample is guaranteed |out| <= ceil_lin. */
            a = fabs(x);
            inst->env[ch] = (a > inst->env[ch])
                            ? a
                            : inst->env[ch] * inst->coef_r
                                  + a * (1.0 - inst->coef_r);
            g = ceil_lin / (inst->env[ch] > 1e-9 ? inst->env[ch] : 1e-9);
            if (g > 1.0)
                g = 1.0;
            inst->g_sm[ch] = (g < inst->g_sm[ch])
                             ? g
                             : inst->g_sm[ch]
                                   + (g - inst->g_sm[ch]) * inst->k_g;
            /* Hard safety clamp: the smoothed gain may never exceed the
             * instantaneous g = min(1, ceil_lin/env), so with env >= |x|
             * every output sample obeys |out| <= ceil_lin. */
            if (inst->g_sm[ch] > g)
                inst->g_sm[ch] = g;
            wet = x * inst->g_sm[ch];

            /* Wet/dry crossfade for the Enable control: e -> 1 applies
             * EQ+limiter, e -> 0 passes the input straight through
             * (EQ-bypassed). The ~30 ms one-pole keeps it click-free. */
            out_p[i] = (LADSPA_Data)(dry + e * (wet - dry));
        }
    }
}

/* ------------------------------------------------------------------ */

static const LADSPA_Descriptor vcbass_descriptor = {
    61700,      /* UniqueID */
    "vcbass",   /* Label    */
    0,          /* Properties: NOT hard-rt-capable (periodic file read) */
    "VC Bass EQ",
    "VC",       /* Maker     */
    "None",     /* Copyright */
    PORT_COUNT,
    vcbass_port_descriptors,
    vcbass_port_names,
    vcbass_port_range_hints,
    NULL,                  /* ImplementationData      */
    vcbass_instantiate,
    vcbass_connect_port,
    vcbass_activate,
    vcbass_run,
    NULL,                  /* run_adding              */
    NULL,                  /* set_run_adding_gain     */
    vcbass_deactivate,
    vcbass_cleanup
};

const LADSPA_Descriptor *ladspa_descriptor(unsigned long index)
{
    return index == 0 ? &vcbass_descriptor : NULL;
}
