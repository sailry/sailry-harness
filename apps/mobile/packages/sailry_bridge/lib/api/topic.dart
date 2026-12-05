import '../src/native.dart';

class TopicUpdates extends NativeHandle {
  TopicUpdates.internal(super.bridge, super.handle);

  Future<void> close() => closeNative();

  Future<String> next() async => await nextValue() as String;
}
