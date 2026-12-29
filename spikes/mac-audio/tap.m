// Spike descartável: process tap do Core Audio (macOS 14.2+), grava 3 s do
// sistema (menos os apps cujo bundle id começa com argv[1..]) e mede o pico.
#import <Foundation/Foundation.h>
#import <CoreAudio/CoreAudio.h>
#import <CoreAudio/CATapDescription.h>
#import <CoreAudio/AudioHardwareTapping.h>

static NSArray<NSNumber*>* processesMatching(NSArray<NSString*>* prefixes) {
  AudioObjectPropertyAddress a = {kAudioHardwarePropertyProcessObjectList, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
  UInt32 size = 0;
  AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &a, 0, NULL, &size);
  UInt32 n = size / sizeof(AudioObjectID);
  AudioObjectID *ids = calloc(n, sizeof(AudioObjectID));
  AudioObjectGetPropertyData(kAudioObjectSystemObject, &a, 0, NULL, &size, ids);
  NSMutableArray *out = [NSMutableArray array];
  for (UInt32 i = 0; i < n; i++) {
    CFStringRef bid = NULL; UInt32 s = sizeof(bid);
    AudioObjectPropertyAddress b = {kAudioProcessPropertyBundleID, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
    if (AudioObjectGetPropertyData(ids[i], &b, 0, NULL, &s, &bid) != noErr || !bid) continue;
    NSString *bs = (__bridge_transfer NSString*)bid;
    UInt32 running = 0; s = sizeof(running);
    AudioObjectPropertyAddress r = {kAudioProcessPropertyIsRunningOutput, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
    AudioObjectGetPropertyData(ids[i], &r, 0, NULL, &s, &running);
    printf("processo %u %s%s\n", ids[i], bs.UTF8String, running ? " (tocando)" : "");
    for (NSString *p in prefixes) if ([bs hasPrefix:p]) [out addObject:@(ids[i])];
  }
  free(ids);
  return out;
}

int main(int argc, char **argv) {
  @autoreleasepool {
    NSMutableArray *prefixes = [NSMutableArray array];
    for (int i = 1; i < argc; i++) [prefixes addObject:@(argv[i])];
    NSArray *excl = processesMatching(prefixes);
    CATapDescription *desc = [[CATapDescription alloc] initStereoGlobalTapButExcludeProcesses:excl];
    desc.name = @"telinha-spike";
    desc.privateTap = YES;
    desc.muteBehavior = CATapUnmuted;
    AudioObjectID tap = kAudioObjectUnknown;
    OSStatus st = AudioHardwareCreateProcessTap(desc, &tap);
    if (st != noErr) { printf("CreateProcessTap: %d\n", (int)st); return 1; }

    AudioObjectPropertyAddress fa = {kAudioTapPropertyFormat, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
    AudioStreamBasicDescription asbd; UInt32 s = sizeof(asbd);
    AudioObjectGetPropertyData(tap, &fa, 0, NULL, &s, &asbd);
    printf("formato: %.0f Hz, %u canais, flags %x, %u bits\n", asbd.mSampleRate, asbd.mChannelsPerFrame, asbd.mFormatFlags, asbd.mBitsPerChannel);

    NSString *aggUID = [NSUUID UUID].UUIDString;
    NSDictionary *agg = @{
      @kAudioAggregateDeviceNameKey: @"telinha-spike",
      @kAudioAggregateDeviceUIDKey: aggUID,
      @kAudioAggregateDeviceIsPrivateKey: @YES,
      @kAudioAggregateDeviceIsStackedKey: @NO,
      @kAudioAggregateDeviceTapAutoStartKey: @YES,
      @kAudioAggregateDeviceTapListKey: @[@{@kAudioSubTapDriftCompensationKey: @YES, @kAudioSubTapUIDKey: desc.UUID.UUIDString}],
    };
    AudioObjectID dev = kAudioObjectUnknown;
    st = AudioHardwareCreateAggregateDevice((__bridge CFDictionaryRef)agg, &dev);
    if (st != noErr) { printf("CreateAggregateDevice: %d\n", (int)st); return 1; }

    __block float peak = 0; __block UInt64 frames = 0;
    AudioDeviceIOProcID proc = NULL;
    dispatch_queue_t q = dispatch_queue_create("tap", DISPATCH_QUEUE_SERIAL);
    st = AudioDeviceCreateIOProcIDWithBlock(&proc, dev, q, ^(const AudioTimeStamp *now, const AudioBufferList *in, const AudioTimeStamp *it, AudioBufferList *out, const AudioTimeStamp *ot) {
      for (UInt32 b = 0; b < in->mNumberBuffers; b++) {
        const float *d = in->mBuffers[b].mData; UInt32 n = in->mBuffers[b].mDataByteSize / sizeof(float);
        for (UInt32 i = 0; i < n; i++) { float v = fabsf(d[i]); if (v > peak) peak = v; }
        if (b == 0) frames += n / (in->mBuffers[0].mNumberChannels ?: 1);
      }
    });
    if (st != noErr) { printf("IOProc: %d\n", (int)st); return 1; }
    AudioDeviceStart(dev, proc);
    [NSThread sleepForTimeInterval:3.0];
    AudioDeviceStop(dev, proc);
    AudioDeviceDestroyIOProcID(dev, proc);
    AudioHardwareDestroyAggregateDevice(dev);
    AudioHardwareDestroyProcessTap(tap);
    printf("quadros: %llu, pico: %.4f\n", frames, peak);
  }
  return 0;
}
