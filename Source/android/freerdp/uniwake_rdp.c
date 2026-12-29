/* Uniwake's additions to FreeRDP's Android JNI layer. */
#include <freerdp/config.h>
#include <jni.h>
#include <freerdp/freerdp.h>
#include <freerdp/error.h>
#include <freerdp/settings.h>
#include "android_disp.h"
#include "android_event.h"
#include "android_freerdp.h"

/* winpr's own JNI_OnLoad, renamed by build-native.sh because everything is one library here. */
extern jint winpr_JNI_OnLoad(JavaVM* vm, void* reserved);

JNIEXPORT void JNICALL Java_com_freerdp_freerdpcore_services_LibFreeRDP_uniwake_1init(JNIEnv* env,
                                                                                      jclass cls)
{
	JavaVM* vm = nullptr;
	if ((*env)->GetJavaVM(env, &vm) == JNI_OK)
		(void)winpr_JNI_OnLoad(vm, nullptr);
}

/* A new desktop size and scale for a running session. */
JNIEXPORT jboolean JNICALL Java_com_freerdp_freerdpcore_services_LibFreeRDP_uniwake_1set_1display(
    JNIEnv* env, jclass cls, jlong instance, jint width, jint height, jint desktopScale,
    jint deviceScale)
{
	freerdp* inst = (freerdp*)instance;
	if (!inst || !inst->context || !inst->context->settings)
		return JNI_FALSE;
	rdpSettings* s = inst->context->settings;
	if (!freerdp_settings_set_uint32(s, FreeRDP_DesktopScaleFactor, (UINT32)desktopScale) ||
	    !freerdp_settings_set_uint32(s, FreeRDP_DeviceScaleFactor, (UINT32)deviceScale))
		return JNI_FALSE;
	return android_disp_send_monitor_layout((androidContext*)inst->context, (UINT32)width,
	                                        (UINT32)height)
	           ? JNI_TRUE
	           : JNI_FALSE;
}

/* Clipboard text as real UTF-8 (JNI's own string functions encode emoji differently). */
JNIEXPORT jboolean JNICALL Java_com_freerdp_freerdpcore_services_LibFreeRDP_uniwake_1send_1clipboard(
    JNIEnv* env, jclass cls, jlong instance, jbyteArray utf8)
{
	freerdp* inst = (freerdp*)instance;
	if (!inst || !inst->context || !utf8)
		return JNI_FALSE;
	const jsize len = (*env)->GetArrayLength(env, utf8);
	jbyte* data = (*env)->GetByteArrayElements(env, utf8, nullptr);
	if (!data)
		return JNI_FALSE;
	ANDROID_EVENT* ev = (ANDROID_EVENT*)android_event_clipboard_new(
	    data, (size_t)len, "text/plain;charset=utf-8", nullptr, 0);
	(*env)->ReleaseByteArrayElements(env, utf8, data, JNI_ABORT);
	if (!ev)
		return JNI_FALSE;
	if (!android_push_event(inst, ev))
	{
		android_event_free(ev);
		return JNI_FALSE;
	}
	return JNI_TRUE;
}

/* The last error's name, such as ERRCONNECT_LOGON_FAILURE. */
JNIEXPORT jstring JNICALL Java_com_freerdp_freerdpcore_services_LibFreeRDP_uniwake_1error_1name(
    JNIEnv* env, jclass cls, jlong instance)
{
	freerdp* inst = (freerdp*)instance;
	const char* name = nullptr;
	if (inst && inst->context)
		name = freerdp_get_last_error_name(freerdp_get_last_error(inst->context));
	return (*env)->NewStringUTF(env, name ? name : "");
}

/* Whether the PC is ready to take the phone's clipboard. */
JNIEXPORT jboolean JNICALL Java_com_freerdp_freerdpcore_services_LibFreeRDP_uniwake_1clipboard_1ready(
    JNIEnv* env, jclass cls, jlong instance)
{
	freerdp* inst = (freerdp*)instance;
	if (!inst || !inst->context)
		return JNI_FALSE;
	const androidContext* afc = (const androidContext*)inst->context;
	return (afc->cliprdr && afc->clipboardSync) ? JNI_TRUE : JNI_FALSE;
}

/* Certificate questions then carry the whole chain, for Android to check. */
JNIEXPORT jboolean JNICALL Java_com_freerdp_freerdpcore_services_LibFreeRDP_uniwake_1prefer_1pem(
    JNIEnv* env, jclass cls, jlong instance)
{
	freerdp* inst = (freerdp*)instance;
	if (!inst || !inst->context || !inst->context->settings)
		return JNI_FALSE;
	return freerdp_settings_set_bool(inst->context->settings, FreeRDP_CertificateCallbackPreferPEM,
	                                 TRUE)
	           ? JNI_TRUE
	           : JNI_FALSE;
}
