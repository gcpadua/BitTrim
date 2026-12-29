#include "mpv_bridge.h"

#include <locale.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#ifdef _WIN32
  #define WIN32_LEAN_AND_MEAN
  #include <windows.h>
  typedef HMODULE bt_lib_handle;
  typedef void* (__stdcall *pfn_wglGetProcAddress)(const char*);
#else
  #include <dlfcn.h>
  typedef void* bt_lib_handle;
  typedef void* (*pfn_glGetProcAddress)(const char*);
#endif

// ---- Minimal stable libmpv ABI definitions (libmpv v2 / client.h + render.h + render_gl.h) ----
typedef struct mpv_handle mpv_handle;
typedef struct mpv_render_context mpv_render_context;

typedef enum mpv_format {
    MPV_FORMAT_NONE   = 0,
    MPV_FORMAT_STRING = 1,
    MPV_FORMAT_FLAG   = 3,
    MPV_FORMAT_INT64  = 4,
    MPV_FORMAT_DOUBLE = 5
} mpv_format;

#define MPV_EVENT_PROPERTY_CHANGE 22

typedef struct mpv_event {
    int event_id;
    int error;
    uint64_t reply_userdata;
    void *data;
} mpv_event;

typedef struct mpv_event_property {
    const char *name;
    mpv_format format;
    void *data;
} mpv_event_property;

typedef enum mpv_render_param_type {
    MPV_RENDER_PARAM_INVALID           = 0,
    MPV_RENDER_PARAM_API_TYPE          = 1,
    MPV_RENDER_PARAM_OPENGL_INIT_PARAMS = 2,
    MPV_RENDER_PARAM_OPENGL_FBO        = 3,
    MPV_RENDER_PARAM_FLIP_Y            = 4,
    MPV_RENDER_PARAM_BLOCK_FOR_TARGET_TIME = 6
} mpv_render_param_type;

typedef struct mpv_render_param {
    mpv_render_param_type type;
    void *data;
} mpv_render_param;

typedef struct mpv_opengl_init_params {
    void *(*get_proc_address)(void *ctx, const char *name);
    void *get_proc_address_ctx;
} mpv_opengl_init_params;

typedef struct mpv_opengl_fbo {
    int fbo;
    int w;
    int h;
    int internal_format;
} mpv_opengl_fbo;

typedef void (*mpv_render_update_fn)(void *cb_ctx);

// libmpv function pointer types
typedef mpv_handle* (*pfn_mpv_create)(void);
typedef int (*pfn_mpv_initialize)(mpv_handle*);
typedef int (*pfn_mpv_set_option_string)(mpv_handle*, const char*, const char*);
typedef int (*pfn_mpv_command)(mpv_handle*, const char**);
typedef int (*pfn_mpv_command_async)(mpv_handle*, uint64_t, const char**);
typedef int (*pfn_mpv_get_property)(mpv_handle*, const char*, mpv_format, void*);
typedef int (*pfn_mpv_set_property)(mpv_handle*, const char*, mpv_format, void*);
typedef int (*pfn_mpv_set_property_async)(mpv_handle*, uint64_t, const char*, mpv_format, void*);
typedef int (*pfn_mpv_observe_property)(mpv_handle*, uint64_t, const char*, mpv_format);
typedef mpv_event* (*pfn_mpv_wait_event)(mpv_handle*, double);
typedef void (*pfn_mpv_terminate_destroy)(mpv_handle*);
typedef const char* (*pfn_mpv_error_string)(int);
typedef int (*pfn_mpv_render_context_create)(mpv_render_context**, mpv_handle*, mpv_render_param*);
typedef void (*pfn_mpv_render_context_set_update_callback)(mpv_render_context*, mpv_render_update_fn, void*);
typedef uint64_t (*pfn_mpv_render_context_update)(mpv_render_context*);
typedef int (*pfn_mpv_render_context_render)(mpv_render_context*, mpv_render_param*);
typedef void (*pfn_mpv_render_context_free)(mpv_render_context*);

// Minimal OpenGL types & constants
typedef unsigned int GLenum;
typedef unsigned int GLuint;
typedef int GLint;
typedef int GLsizei;

#define BT_GL_TEXTURE_2D              0x0DE1
#define BT_GL_RGBA                    0x1908
#define BT_GL_RGBA8                   0x8058
#define BT_GL_UNSIGNED_BYTE           0x1401
#define BT_GL_TEXTURE_MIN_FILTER      0x2801
#define BT_GL_TEXTURE_MAG_FILTER      0x2800
#define BT_GL_TEXTURE_WRAP_S          0x2802
#define BT_GL_TEXTURE_WRAP_T          0x2803
#define BT_GL_LINEAR                  0x2601
#define BT_GL_CLAMP_TO_EDGE           0x812F
#define BT_GL_FRAMEBUFFER             0x8D40
#define BT_GL_COLOR_ATTACHMENT0       0x8CE0
#define BT_GL_FRAMEBUFFER_BINDING     0x8CA6
#define BT_GL_VIEWPORT                0x0BA2

#ifdef _WIN32
  #define GL_API __stdcall
#else
  #define GL_API
#endif

typedef void (GL_API *pfn_glGenFramebuffers)(GLsizei, GLuint*);
typedef void (GL_API *pfn_glBindFramebuffer)(GLenum, GLuint);
typedef void (GL_API *pfn_glFramebufferTexture2D)(GLenum, GLenum, GLenum, GLuint, GLint);
typedef void (GL_API *pfn_glDeleteFramebuffers)(GLsizei, const GLuint*);
typedef void (GL_API *pfn_glGenTextures)(GLsizei, GLuint*);
typedef void (GL_API *pfn_glBindTexture)(GLenum, GLuint);
typedef void (GL_API *pfn_glTexImage2D)(GLenum, GLint, GLint, GLsizei, GLsizei, GLint, GLenum, GLenum, const void*);
typedef void (GL_API *pfn_glTexParameteri)(GLenum, GLenum, GLint);
typedef void (GL_API *pfn_glDeleteTextures)(GLsizei, const GLuint*);
typedef void (GL_API *pfn_glGetIntegerv)(GLenum, GLint*);
typedef void (GL_API *pfn_glViewport)(GLint, GLint, GLsizei, GLsizei);

enum {
    PROP_TIME_POS = 1,
    PROP_DURATION = 2,
    PROP_PAUSE    = 3
};

struct bt_mpv_ctx {
    bt_lib_handle lib;
    mpv_handle* mpv;
    mpv_render_context* render_ctx;

    // mpv symbols
    pfn_mpv_create create;
    pfn_mpv_initialize initialize;
    pfn_mpv_set_option_string set_option_string;
    pfn_mpv_command command;
    pfn_mpv_command_async command_async;
    pfn_mpv_get_property get_property;
    pfn_mpv_set_property set_property;
    pfn_mpv_set_property_async set_property_async;
    pfn_mpv_observe_property observe_property;
    pfn_mpv_wait_event wait_event;
    pfn_mpv_terminate_destroy terminate_destroy;
    pfn_mpv_error_string error_string;
    pfn_mpv_render_context_create render_context_create;
    pfn_mpv_render_context_set_update_callback render_context_set_update_callback;
    pfn_mpv_render_context_update render_context_update;
    pfn_mpv_render_context_render render_context_render;
    pfn_mpv_render_context_free render_context_free;

    // OpenGL loader & functions
    bt_lib_handle gl_lib;
#ifdef _WIN32
    pfn_wglGetProcAddress wgl_get_proc;
#else
    pfn_glGetProcAddress egl_get_proc;
    pfn_glGetProcAddress glx_get_proc;
#endif
    pfn_glGenFramebuffers glGenFramebuffers;
    pfn_glBindFramebuffer glBindFramebuffer;
    pfn_glFramebufferTexture2D glFramebufferTexture2D;
    pfn_glDeleteFramebuffers glDeleteFramebuffers;
    pfn_glGenTextures glGenTextures;
    pfn_glBindTexture glBindTexture;
    pfn_glTexImage2D glTexImage2D;
    pfn_glTexParameteri glTexParameteri;
    pfn_glDeleteTextures glDeleteTextures;
    pfn_glGetIntegerv glGetIntegerv;
    pfn_glViewport glViewport;

    GLuint fbo;
    GLuint tex;
    int fbo_w;
    int fbo_h;
    volatile int needs_redraw;

    // Lock-free cached properties updated asynchronously by mpv_observe_property
    double cached_time_pos;
    double cached_duration;
    int    cached_paused;
};

static void set_err(char* buf, int len, const char* msg) {
    if (buf && len > 0) {
        snprintf(buf, (size_t)len, "%s", msg ? msg : "unknown error");
    }
}

static void* load_sym(bt_lib_handle lib, const char* name) {
#ifdef _WIN32
    return (void*)GetProcAddress(lib, name);
#else
    return dlsym(lib, name);
#endif
}

static bt_lib_handle open_mpv_lib(const char* custom_path) {
#ifdef _WIN32
    if (custom_path && custom_path[0] != '\0') {
        int wlen = MultiByteToWideChar(CP_UTF8, 0, custom_path, -1, NULL, 0);
        if (wlen > 0) {
            wchar_t* wpath = (wchar_t*)malloc((size_t)wlen * sizeof(wchar_t));
            if (wpath) {
                MultiByteToWideChar(CP_UTF8, 0, custom_path, -1, wpath, wlen);
                HMODULE h = LoadLibraryW(wpath);
                free(wpath);
                if (h) return h;
            }
        }
    }
    const char* names[] = {"libmpv-2.dll", "mpv-2.dll", "mpv-1.dll", NULL};
    for (int i = 0; names[i]; i++) {
        HMODULE h = LoadLibraryA(names[i]);
        if (h) return h;
    }
    return NULL;
#else
    if (custom_path && custom_path[0] != '\0') {
        void* h = dlopen(custom_path, RTLD_LAZY | RTLD_LOCAL);
        if (h) return h;
    }
    const char* names[] = {"libmpv.so.2", "libmpv.so", "libmpv.so.1", NULL};
    for (int i = 0; names[i]; i++) {
        void* h = dlopen(names[i], RTLD_LAZY | RTLD_LOCAL);
        if (h) return h;
    }
    return NULL;
#endif
}

static void* bt_gl_get_proc_address(void* opaque, const char* name) {
    bt_mpv_ctx* ctx = (bt_mpv_ctx*)opaque;
    if (!ctx || !name) return NULL;
#ifdef _WIN32
    void* p = NULL;
    if (ctx->wgl_get_proc) {
        p = ctx->wgl_get_proc(name);
        if (p == (void*)0x1 || p == (void*)0x2 || p == (void*)0x3 || p == (void*)-1) {
            p = NULL;
        }
    }
    if (!p && ctx->gl_lib) {
        p = (void*)GetProcAddress(ctx->gl_lib, name);
    }
    return p;
#else
    void* p = NULL;
    if (ctx->egl_get_proc) {
        p = ctx->egl_get_proc(name);
    }
    if (!p && ctx->glx_get_proc) {
        p = ctx->glx_get_proc(name);
    }
    if (!p && ctx->gl_lib) {
        p = dlsym(ctx->gl_lib, name);
    }
    if (!p) {
        p = dlsym(RTLD_DEFAULT, name);
    }
    return p;
#endif
}

static void on_mpv_render_update(void* cb_ctx) {
    bt_mpv_ctx* ctx = (bt_mpv_ctx*)cb_ctx;
    if (ctx) {
        ctx->needs_redraw = 1;
    }
}

bt_mpv_ctx* bt_mpv_create(const char* lib_path, char* err_buf, int err_buf_len) {
    setlocale(LC_NUMERIC, "C");

    bt_lib_handle lib = open_mpv_lib(lib_path);
    if (!lib) {
        set_err(err_buf, err_buf_len, "could not load libmpv (libmpv-2.dll / libmpv.so.2)");
        return NULL;
    }

    bt_mpv_ctx* ctx = (bt_mpv_ctx*)calloc(1, sizeof(bt_mpv_ctx));
    if (!ctx) {
        set_err(err_buf, err_buf_len, "out of memory");
        return NULL;
    }
    ctx->lib = lib;
    ctx->cached_paused = 1;

    #define LOAD_MPV(field, sym) \
        ctx->field = (pfn_##sym)load_sym(lib, #sym); \
        if (!ctx->field) { \
            set_err(err_buf, err_buf_len, "missing libmpv symbol: " #sym); \
            free(ctx); \
            return NULL; \
        }

    LOAD_MPV(create, mpv_create);
    LOAD_MPV(initialize, mpv_initialize);
    LOAD_MPV(set_option_string, mpv_set_option_string);
    LOAD_MPV(command, mpv_command);
    LOAD_MPV(command_async, mpv_command_async);
    LOAD_MPV(get_property, mpv_get_property);
    LOAD_MPV(set_property, mpv_set_property);
    LOAD_MPV(set_property_async, mpv_set_property_async);
    LOAD_MPV(observe_property, mpv_observe_property);
    LOAD_MPV(wait_event, mpv_wait_event);
    LOAD_MPV(terminate_destroy, mpv_terminate_destroy);
    LOAD_MPV(error_string, mpv_error_string);
    LOAD_MPV(render_context_create, mpv_render_context_create);
    LOAD_MPV(render_context_set_update_callback, mpv_render_context_set_update_callback);
    LOAD_MPV(render_context_update, mpv_render_context_update);
    LOAD_MPV(render_context_render, mpv_render_context_render);
    LOAD_MPV(render_context_free, mpv_render_context_free);
    #undef LOAD_MPV

    ctx->mpv = ctx->create();
    if (!ctx->mpv) {
        set_err(err_buf, err_buf_len, "mpv_create failed");
        free(ctx);
        return NULL;
    }

    ctx->set_option_string(ctx->mpv, "vo", "libmpv");
    ctx->set_option_string(ctx->mpv, "hwdec", "auto-safe");
    ctx->set_option_string(ctx->mpv, "keep-open", "yes");
    ctx->set_option_string(ctx->mpv, "pause", "yes");
    ctx->set_option_string(ctx->mpv, "hr-seek", "yes");
    ctx->set_option_string(ctx->mpv, "osd-level", "0");
    ctx->set_option_string(ctx->mpv, "config", "no");
    ctx->set_option_string(ctx->mpv, "terminal", "no");

    int rc = ctx->initialize(ctx->mpv);
    if (rc < 0) {
        set_err(err_buf, err_buf_len, ctx->error_string(rc));
        ctx->terminate_destroy(ctx->mpv);
        free(ctx);
        return NULL;
    }

    // Observe properties asynchronously so UI reads never stall on mpv core locks
    ctx->observe_property(ctx->mpv, PROP_TIME_POS, "time-pos", MPV_FORMAT_DOUBLE);
    ctx->observe_property(ctx->mpv, PROP_DURATION, "duration", MPV_FORMAT_DOUBLE);
    ctx->observe_property(ctx->mpv, PROP_PAUSE, "pause", MPV_FORMAT_FLAG);

    return ctx;
}

int bt_mpv_init_gl(bt_mpv_ctx* ctx, char* err_buf, int err_buf_len) {
    if (!ctx || !ctx->mpv) {
        set_err(err_buf, err_buf_len, "mpv context not created");
        return -1;
    }
    if (ctx->render_ctx) {
        return 0;
    }

#ifdef _WIN32
    ctx->gl_lib = GetModuleHandleA("opengl32.dll");
    if (!ctx->gl_lib) {
        ctx->gl_lib = LoadLibraryA("opengl32.dll");
    }
    if (ctx->gl_lib) {
        ctx->wgl_get_proc = (pfn_wglGetProcAddress)GetProcAddress(ctx->gl_lib, "wglGetProcAddress");
    }
#else
    void* egl = dlopen("libEGL.so.1", RTLD_LAZY | RTLD_NOLOAD);
    if (egl) {
        ctx->egl_get_proc = (pfn_glGetProcAddress)dlsym(egl, "eglGetProcAddress");
    }
    void* glx = dlopen("libGLX.so.0", RTLD_LAZY | RTLD_NOLOAD);
    if (!glx) {
        glx = dlopen("libGL.so.1", RTLD_LAZY | RTLD_NOLOAD);
    }
    if (!glx) {
        glx = dlopen("libGL.so.1", RTLD_LAZY | RTLD_LOCAL);
    }
    ctx->gl_lib = glx;
    if (glx) {
        ctx->glx_get_proc = (pfn_glGetProcAddress)dlsym(glx, "glXGetProcAddressARB");
        if (!ctx->glx_get_proc) {
            ctx->glx_get_proc = (pfn_glGetProcAddress)dlsym(glx, "glXGetProcAddress");
        }
    }
#endif

    #define LOAD_GL(fn) \
        ctx->fn = (pfn_##fn)bt_gl_get_proc_address(ctx, #fn); \
        if (!ctx->fn) { \
            set_err(err_buf, err_buf_len, "missing OpenGL function: " #fn); \
            return -1; \
        }

    LOAD_GL(glGenFramebuffers);
    LOAD_GL(glBindFramebuffer);
    LOAD_GL(glFramebufferTexture2D);
    LOAD_GL(glDeleteFramebuffers);
    LOAD_GL(glGenTextures);
    LOAD_GL(glBindTexture);
    LOAD_GL(glTexImage2D);
    LOAD_GL(glTexParameteri);
    LOAD_GL(glDeleteTextures);
    LOAD_GL(glGetIntegerv);
    LOAD_GL(glViewport);
    #undef LOAD_GL

    mpv_opengl_init_params gl_init = {
        .get_proc_address = bt_gl_get_proc_address,
        .get_proc_address_ctx = ctx
    };
    mpv_render_param params[] = {
        { MPV_RENDER_PARAM_API_TYPE, (void*)"opengl" },
        { MPV_RENDER_PARAM_OPENGL_INIT_PARAMS, &gl_init },
        { MPV_RENDER_PARAM_INVALID, NULL }
    };

    int rc = ctx->render_context_create(&ctx->render_ctx, ctx->mpv, params);
    if (rc < 0) {
        set_err(err_buf, err_buf_len, ctx->error_string(rc));
        return rc;
    }

    ctx->render_context_set_update_callback(ctx->render_ctx, on_mpv_render_update, ctx);
    ctx->needs_redraw = 1;
    return 0;
}

int bt_mpv_load_file(bt_mpv_ctx* ctx, const char* path) {
    if (!ctx || !ctx->mpv || !path) return -1;
    int paused = 1;
    ctx->cached_paused = 1;
    ctx->cached_time_pos = 0.0;
    ctx->set_property_async(ctx->mpv, 0, "pause", MPV_FORMAT_FLAG, &paused);
    const char* cmd[] = { "loadfile", path, "replace", NULL };
    int rc = ctx->command_async(ctx->mpv, 0, cmd);
    ctx->needs_redraw = 1;
    return rc;
}

void bt_mpv_stop(bt_mpv_ctx* ctx) {
    if (!ctx || !ctx->mpv) return;
    int paused = 1;
    ctx->cached_paused = 1;
    ctx->cached_time_pos = 0.0;
    ctx->cached_duration = 0.0;
    ctx->set_property_async(ctx->mpv, 0, "pause", MPV_FORMAT_FLAG, &paused);
    const char* cmd[] = { "stop", NULL };
    ctx->command_async(ctx->mpv, 0, cmd);
}

void bt_mpv_set_pause(bt_mpv_ctx* ctx, int paused) {
    if (!ctx || !ctx->mpv) return;
    int flag = paused ? 1 : 0;
    ctx->cached_paused = flag;
    ctx->set_property_async(ctx->mpv, 0, "pause", MPV_FORMAT_FLAG, &flag);
}

int bt_mpv_get_pause(bt_mpv_ctx* ctx) {
    if (!ctx) return 1;
    return ctx->cached_paused;
}

void bt_mpv_seek(bt_mpv_ctx* ctx, double seconds) {
    if (!ctx || !ctx->mpv) return;
    if (seconds < 0) seconds = 0;
    ctx->cached_time_pos = seconds;
    char buf[64];
    snprintf(buf, sizeof(buf), "%.3f", seconds);
    const char* cmd[] = { "seek", buf, "absolute+exact", NULL };
    ctx->command_async(ctx->mpv, 0, cmd);
    ctx->needs_redraw = 1;
}

void bt_mpv_seek_fast(bt_mpv_ctx* ctx, double seconds) {
    if (!ctx || !ctx->mpv) return;
    if (seconds < 0) seconds = 0;
    ctx->cached_time_pos = seconds;
    char buf[64];
    snprintf(buf, sizeof(buf), "%.3f", seconds);
    const char* cmd[] = { "seek", buf, "absolute+keyframes", NULL };
    ctx->command_async(ctx->mpv, 0, cmd);
    ctx->needs_redraw = 1;
}

void bt_mpv_frame_step(bt_mpv_ctx* ctx, int forward) {
    if (!ctx || !ctx->mpv) return;
    const char* cmd[] = { forward ? "frame-step" : "frame-back-step", NULL };
    ctx->command_async(ctx->mpv, 0, cmd);
    ctx->needs_redraw = 1;
}

void bt_mpv_set_volume(bt_mpv_ctx* ctx, double volume) {
    if (!ctx || !ctx->mpv) return;
    if (volume < 0) volume = 0;
    if (volume > 100) volume = 100;
    ctx->set_property_async(ctx->mpv, 0, "volume", MPV_FORMAT_DOUBLE, &volume);
}

double bt_mpv_get_time_pos(bt_mpv_ctx* ctx) {
    if (!ctx) return 0.0;
    return ctx->cached_time_pos;
}

double bt_mpv_get_duration(bt_mpv_ctx* ctx) {
    if (!ctx) return 0.0;
    return ctx->cached_duration;
}

void bt_mpv_poll_events(bt_mpv_ctx* ctx) {
    if (!ctx || !ctx->mpv) return;
    for (;;) {
        mpv_event* ev = ctx->wait_event(ctx->mpv, 0.0);
        if (!ev || ev->event_id == 0) {
            break;
        }
        if (ev->event_id == MPV_EVENT_PROPERTY_CHANGE && ev->data) {
            mpv_event_property* prop = (mpv_event_property*)ev->data;
            if (prop->data) {
                switch (ev->reply_userdata) {
                    case PROP_TIME_POS:
                        if (prop->format == MPV_FORMAT_DOUBLE) {
                            ctx->cached_time_pos = *(double*)prop->data;
                        }
                        break;
                    case PROP_DURATION:
                        if (prop->format == MPV_FORMAT_DOUBLE) {
                            ctx->cached_duration = *(double*)prop->data;
                        }
                        break;
                    case PROP_PAUSE:
                        if (prop->format == MPV_FORMAT_FLAG) {
                            ctx->cached_paused = *(int*)prop->data;
                        }
                        break;
                }
            }
        }
    }
}

static void ensure_fbo(bt_mpv_ctx* ctx, int width, int height) {
    if (width < 16) width = 16;
    if (height < 16) height = 16;
    if (ctx->fbo != 0 && ctx->tex != 0 && ctx->fbo_w == width && ctx->fbo_h == height) {
        return;
    }

    GLint prev_fbo = 0;
    ctx->glGetIntegerv(BT_GL_FRAMEBUFFER_BINDING, &prev_fbo);

    if (ctx->tex == 0) {
        ctx->glGenTextures(1, &ctx->tex);
    }
    ctx->glBindTexture(BT_GL_TEXTURE_2D, ctx->tex);
    ctx->glTexImage2D(BT_GL_TEXTURE_2D, 0, BT_GL_RGBA8, width, height, 0, BT_GL_RGBA, BT_GL_UNSIGNED_BYTE, NULL);
    ctx->glTexParameteri(BT_GL_TEXTURE_2D, BT_GL_TEXTURE_MIN_FILTER, BT_GL_LINEAR);
    ctx->glTexParameteri(BT_GL_TEXTURE_2D, BT_GL_TEXTURE_MAG_FILTER, BT_GL_LINEAR);
    ctx->glTexParameteri(BT_GL_TEXTURE_2D, BT_GL_TEXTURE_WRAP_S, BT_GL_CLAMP_TO_EDGE);
    ctx->glTexParameteri(BT_GL_TEXTURE_2D, BT_GL_TEXTURE_WRAP_T, BT_GL_CLAMP_TO_EDGE);
    ctx->glBindTexture(BT_GL_TEXTURE_2D, 0);

    if (ctx->fbo == 0) {
        ctx->glGenFramebuffers(1, &ctx->fbo);
    }
    ctx->glBindFramebuffer(BT_GL_FRAMEBUFFER, ctx->fbo);
    ctx->glFramebufferTexture2D(BT_GL_FRAMEBUFFER, BT_GL_COLOR_ATTACHMENT0, BT_GL_TEXTURE_2D, ctx->tex, 0);
    ctx->glBindFramebuffer(BT_GL_FRAMEBUFFER, (GLuint)prev_fbo);

    ctx->fbo_w = width;
    ctx->fbo_h = height;
    ctx->needs_redraw = 1;
}

uint32_t bt_mpv_render_gl(bt_mpv_ctx* ctx, int width, int height) {
    if (!ctx || !ctx->render_ctx) return 0;

    ensure_fbo(ctx, width, height);

    uint64_t flags = ctx->render_context_update(ctx->render_ctx);
    if ((flags & 1) || ctx->needs_redraw) {
        ctx->needs_redraw = 0;

        GLint prev_fbo = 0;
        GLint prev_vp[4] = {0, 0, 0, 0};
        ctx->glGetIntegerv(BT_GL_FRAMEBUFFER_BINDING, &prev_fbo);
        ctx->glGetIntegerv(BT_GL_VIEWPORT, prev_vp);

        mpv_opengl_fbo fbo_param = {
            .fbo = (int)ctx->fbo,
            .w = ctx->fbo_w,
            .h = ctx->fbo_h,
            .internal_format = 0
        };
        int flip_y = 0;
        int block_target = 0;
        mpv_render_param params[] = {
            { MPV_RENDER_PARAM_OPENGL_FBO, &fbo_param },
            { MPV_RENDER_PARAM_FLIP_Y, &flip_y },
            { MPV_RENDER_PARAM_BLOCK_FOR_TARGET_TIME, &block_target },
            { MPV_RENDER_PARAM_INVALID, NULL }
        };
        ctx->render_context_render(ctx->render_ctx, params);

        ctx->glBindFramebuffer(BT_GL_FRAMEBUFFER, (GLuint)prev_fbo);
        ctx->glViewport(prev_vp[0], prev_vp[1], prev_vp[2], prev_vp[3]);
    }

    return (uint32_t)ctx->tex;
}

void bt_mpv_destroy(bt_mpv_ctx* ctx) {
    if (!ctx) return;
    if (ctx->render_ctx) {
        ctx->render_context_free(ctx->render_ctx);
        ctx->render_ctx = NULL;
    }
    if (ctx->fbo && ctx->glDeleteFramebuffers) {
        ctx->glDeleteFramebuffers(1, &ctx->fbo);
        ctx->fbo = 0;
    }
    if (ctx->tex && ctx->glDeleteTextures) {
        ctx->glDeleteTextures(1, &ctx->tex);
        ctx->tex = 0;
    }
    if (ctx->mpv) {
        ctx->terminate_destroy(ctx->mpv);
        ctx->mpv = NULL;
    }
    free(ctx);
}
