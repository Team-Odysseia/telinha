// Captura de áudio no macOS com process taps do Core Audio (macOS 14.2+).
// Exposto ao Rust por uma API C pequena (ver audio/macos.rs).
#import <AppKit/AppKit.h>
#import <CoreAudio/AudioHardwareTapping.h>
#import <CoreAudio/CATapDescription.h>
#import <CoreAudio/CoreAudio.h>
#import <CoreGraphics/CoreGraphics.h>
#import <Foundation/Foundation.h>

typedef void (*telinha_audio_cb)(void *ctx, const float *interleaved, uint32_t frames, uint32_t channels, double rate);
typedef void (*telinha_app_cb)(void *ctx, const char *bundle_id, const char *name, int playing);

static NSString *bundleOf(AudioObjectID obj) {
  AudioObjectPropertyAddress a = {kAudioProcessPropertyBundleID, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
  CFStringRef bid = NULL;
  UInt32 s = sizeof(bid);
  if (AudioObjectGetPropertyData(obj, &a, 0, NULL, &s, &bid) != noErr || !bid) return nil;
  return (__bridge_transfer NSString *)bid;
}

static BOOL isPlaying(AudioObjectID obj) {
  AudioObjectPropertyAddress a = {kAudioProcessPropertyIsRunningOutput, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
  UInt32 v = 0, s = sizeof(v);
  AudioObjectGetPropertyData(obj, &a, 0, NULL, &s, &v);
  return v != 0;
}

static NSArray<NSNumber *> *audioProcesses(void) {
  AudioObjectPropertyAddress a = {kAudioHardwarePropertyProcessObjectList, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
  UInt32 size = 0;
  if (AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &a, 0, NULL, &size) != noErr) return @[];
  UInt32 n = size / sizeof(AudioObjectID);
  AudioObjectID *ids = calloc(n, sizeof(AudioObjectID));
  AudioObjectGetPropertyData(kAudioObjectSystemObject, &a, 0, NULL, &size, ids);
  NSMutableArray *out = [NSMutableArray arrayWithCapacity:n];
  for (UInt32 i = 0; i < n; i++) [out addObject:@(ids[i])];
  free(ids);
  return out;
}

// Um processo de áudio "pertence" a um padrão quando o bundle id começa com ele
// (cobre os helpers: com.google.Chrome.helper) ou o contém sem diferenciar
// maiúsculas (padrões por nome, ex.: "fluxer").
static BOOL matches(NSString *bundle, NSArray<NSString *> *patterns) {
  for (NSString *p in patterns) {
    if (p.length == 0) continue;
    if ([bundle hasPrefix:p]) return YES;
    // O Safari toca o som num processo do WebKit, não no dele.
    if ([p hasPrefix:@"com.apple.Safari"] && [bundle hasPrefix:@"com.apple.WebKit"]) return YES;
    if ([bundle rangeOfString:p options:NSCaseInsensitiveSearch].location != NSNotFound) return YES;
  }
  return NO;
}

static NSArray<NSNumber *> *matching(const char **patterns, int count) {
  NSMutableArray<NSString *> *pats = [NSMutableArray array];
  for (int i = 0; i < count; i++) [pats addObject:@(patterns[i])];
  NSMutableArray<NSNumber *> *procs = [NSMutableArray array];
  for (NSNumber *o in audioProcesses()) {
    NSString *b = bundleOf(o.unsignedIntValue);
    if (b && matches(b, pats)) [procs addObject:o];
  }
  return procs;
}

// Processos de áudio que casam com os padrões (para saber quando refazer o tap).
int telinha_matching(const char **patterns, int count, uint32_t *out, int max) {
  @autoreleasepool {
    NSArray<NSNumber *> *procs = [matching(patterns, count) sortedArrayUsingSelector:@selector(compare:)];
    int n = 0;
    for (NSNumber *o in procs) {
      if (n >= max) break;
      out[n++] = o.unsignedIntValue;
    }
    return n;
  }
}

void telinha_list_apps(telinha_app_cb cb, void *ctx) {
  @autoreleasepool {
    NSMutableSet<NSString *> *playing = [NSMutableSet set];
    for (NSNumber *o in audioProcesses()) {
      NSString *b = bundleOf(o.unsignedIntValue);
      if (b && isPlaying(o.unsignedIntValue)) [playing addObject:b];
    }
    NSMutableSet *seen = [NSMutableSet set];
    for (NSRunningApplication *app in NSWorkspace.sharedWorkspace.runningApplications) {
      NSString *bid = app.bundleIdentifier;
      if (!bid || app.activationPolicy != NSApplicationActivationPolicyRegular || [seen containsObject:bid]) continue;
      if (app.processIdentifier == NSProcessInfo.processInfo.processIdentifier) continue;
      [seen addObject:bid];
      BOOL on = NO;
      for (NSString *p in playing) if ([p hasPrefix:bid]) { on = YES; break; }
      cb(ctx, bid.UTF8String, (app.localizedName ?: bid).UTF8String, on);
    }
  }
}

// Bundle id do app dono da janela (para "áudio daquele app"). 0 = achou.
int telinha_window_bundle(uint32_t window_id, char *out, int len) {
  @autoreleasepool {
    CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionIncludingWindow, window_id);
    if (!list) return -1;
    NSArray *arr = (__bridge_transfer NSArray *)list;
    if (arr.count == 0) return -1;
    NSNumber *pid = arr[0][(__bridge NSString *)kCGWindowOwnerPID];
    NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid.intValue];
    if (!app.bundleIdentifier) return -1;
    strlcpy(out, app.bundleIdentifier.UTF8String, len);
    return 0;
  }
}

typedef struct {
  AudioObjectID tap, device;
  AudioDeviceIOProcID proc;
  void *queue; // dispatch_queue_t retido (CFBridgingRetain)
  float *scratch;
  uint32_t scratchFrames;
} TelinhaTap;

static void fail(char *err, int len, NSString *msg, OSStatus st) {
  if (err && len > 0) strlcpy(err, [NSString stringWithFormat:@"%@ (%d)", msg, (int)st].UTF8String, len);
}

// include = 1: só os processos que casam com os padrões (áudio de apps);
// include = 0: o sistema todo menos eles (tela inteira sem os apps de voz).
void *telinha_tap_start(int include, const char **patterns, int count, telinha_audio_cb cb, void *ctx, char *err, int errlen) {
  @autoreleasepool {
    NSArray<NSNumber *> *procs = matching(patterns, count);
    CATapDescription *desc = include ? [[CATapDescription alloc] initStereoMixdownOfProcesses:procs]
                                     : [[CATapDescription alloc] initStereoGlobalTapButExcludeProcesses:procs];
    desc.name = @"Telinha";
    desc.privateTap = YES;
    desc.muteBehavior = CATapUnmuted;

    TelinhaTap *t = calloc(1, sizeof(TelinhaTap));
    OSStatus st = AudioHardwareCreateProcessTap(desc, &t->tap);
    if (st != noErr) {
      fail(err, errlen, @"não foi possível capturar o áudio", st);
      free(t);
      return NULL;
    }
    AudioObjectPropertyAddress fa = {kAudioTapPropertyFormat, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
    AudioStreamBasicDescription asbd = {0};
    UInt32 s = sizeof(asbd);
    AudioObjectGetPropertyData(t->tap, &fa, 0, NULL, &s, &asbd);
    double rate = asbd.mSampleRate > 0 ? asbd.mSampleRate : 48000;

    NSDictionary *agg = @{
      @kAudioAggregateDeviceNameKey : @"Telinha",
      @kAudioAggregateDeviceUIDKey : [NSUUID UUID].UUIDString,
      @kAudioAggregateDeviceIsPrivateKey : @YES,
      @kAudioAggregateDeviceIsStackedKey : @NO,
      @kAudioAggregateDeviceTapAutoStartKey : @YES,
      @kAudioAggregateDeviceTapListKey : @[ @{@kAudioSubTapDriftCompensationKey : @YES, @kAudioSubTapUIDKey : desc.UUID.UUIDString} ],
    };
    st = AudioHardwareCreateAggregateDevice((__bridge CFDictionaryRef)agg, &t->device);
    if (st != noErr) {
      fail(err, errlen, @"não foi possível abrir o áudio", st);
      AudioHardwareDestroyProcessTap(t->tap);
      free(t);
      return NULL;
    }
    t->scratchFrames = 8192;
    t->scratch = calloc(t->scratchFrames * 2, sizeof(float));
    TelinhaTap *tt = t;
    dispatch_queue_t q = dispatch_queue_create("telinha.audio", DISPATCH_QUEUE_SERIAL);
    t->queue = (void *)CFBridgingRetain(q);
    st = AudioDeviceCreateIOProcIDWithBlock(&t->proc, t->device, q,
      ^(const AudioTimeStamp *now, const AudioBufferList *in, const AudioTimeStamp *it, AudioBufferList *out, const AudioTimeStamp *ot) {
        if (in->mNumberBuffers == 0) return;
        if (in->mNumberBuffers == 1) {
          // Já intercalado.
          UInt32 ch = in->mBuffers[0].mNumberChannels ?: 1;
          UInt32 frames = in->mBuffers[0].mDataByteSize / sizeof(float) / ch;
          cb(ctx, in->mBuffers[0].mData, frames, ch, rate);
          return;
        }
        // Um buffer por canal: intercala os dois primeiros.
        UInt32 ch = in->mNumberBuffers >= 2 ? 2 : 1;
        UInt32 frames = in->mBuffers[0].mDataByteSize / sizeof(float);
        if (frames > tt->scratchFrames) frames = tt->scratchFrames;
        for (UInt32 c = 0; c < ch; c++) {
          const float *src = in->mBuffers[c].mData;
          for (UInt32 i = 0; i < frames; i++) tt->scratch[i * ch + c] = src[i];
        }
        cb(ctx, tt->scratch, frames, ch, rate);
      });
    if (st == noErr) st = AudioDeviceStart(t->device, t->proc);
    if (st != noErr) {
      fail(err, errlen, @"não foi possível iniciar o áudio", st);
      if (t->proc) AudioDeviceDestroyIOProcID(t->device, t->proc);
      AudioHardwareDestroyAggregateDevice(t->device);
      AudioHardwareDestroyProcessTap(t->tap);
      CFBridgingRelease(t->queue);
      free(t->scratch);
      free(t);
      return NULL;
    }
    return t;
  }
}

void telinha_tap_stop(void *handle) {
  TelinhaTap *t = handle;
  if (!t) return;
  AudioDeviceStop(t->device, t->proc);
  AudioDeviceDestroyIOProcID(t->device, t->proc);
  // Espera algum bloco ainda em andamento antes de liberar a memória e o contexto.
  dispatch_queue_t q = (__bridge_transfer dispatch_queue_t)t->queue;
  dispatch_sync(q, ^{});
  AudioHardwareDestroyAggregateDevice(t->device);
  AudioHardwareDestroyProcessTap(t->tap);
  free(t->scratch);
  free(t);
}
