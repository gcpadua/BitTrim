#ifndef BITTRIM_MPV_BRIDGE_H
#define BITTRIM_MPV_BRIDGE_H

#include <stdint.h>

typedef struct bt_mpv_ctx bt_mpv_ctx;

// Creates and initializes an mpv instance by dynamically loading libmpv.
// lib_path may be NULL/empty to search default system library names.
// Returns NULL on failure and writes error message to err_buf.
bt_mpv_ctx* bt_mpv_create(const char* lib_path, char* err_buf, int err_buf_len);

// Initializes the mpv OpenGL render context. MUST be called on the thread
// with an active OpenGL context (e.g. inside GLFW render loop).
int bt_mpv_init_gl(bt_mpv_ctx* ctx, char* err_buf, int err_buf_len);

// Loads a media file into mpv (starts paused on first frame).
int bt_mpv_load_file(bt_mpv_ctx* ctx, const char* path);

// Stops playback and unloads the current media file.
void bt_mpv_stop(bt_mpv_ctx* ctx);

// Playback controls
void bt_mpv_set_pause(bt_mpv_ctx* ctx, int paused);
int  bt_mpv_get_pause(bt_mpv_ctx* ctx);
void bt_mpv_seek(bt_mpv_ctx* ctx, double seconds);
void bt_mpv_seek_fast(bt_mpv_ctx* ctx, double seconds);
void bt_mpv_frame_step(bt_mpv_ctx* ctx, int forward);
void bt_mpv_set_volume(bt_mpv_ctx* ctx, double volume);
double bt_mpv_get_time_pos(bt_mpv_ctx* ctx);
double bt_mpv_get_duration(bt_mpv_ctx* ctx);

// Drains pending mpv events (non-blocking) and updates cached property values.
void bt_mpv_poll_events(bt_mpv_ctx* ctx);

// Renders the latest video frame into an internal OpenGL FBO of size (width x height)
// if a new frame is available or the size changed. Returns the OpenGL texture ID (GLuint).
uint32_t bt_mpv_render_gl(bt_mpv_ctx* ctx, int width, int height);

// Frees OpenGL resources, mpv render context, and terminates mpv.
void bt_mpv_destroy(bt_mpv_ctx* ctx);

#endif // BITTRIM_MPV_BRIDGE_H
