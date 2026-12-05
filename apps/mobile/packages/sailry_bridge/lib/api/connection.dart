import '../src/native.dart';
import 'commands.dart';
import 'conversation.dart';
import 'ports.dart';
import 'status.dart';
import 'topic.dart';
import 'transfers/download.dart';
import 'transfers/upload.dart';
import 'usage.dart';

class Connection extends NativeHandle {
  Connection.internal(super.bridge, super.handle);

  Future<void> close() => closeNative();

  Future<String> prepare({required String command}) async =>
      await invoke('prepare', {'command': command}) as String;

  Future<TaskAdmission> prepareTask({required String command}) async {
    final value = await invoke('prepare_task', {'command': command});
    final handle = nativeHandle(value, 'task_admission');
    return TaskAdmission.internal(
      bridge,
      handle,
      (value as Map<String, dynamic>)['request'] as String,
    );
  }

  Future<String> execute({required String request}) async =>
      await invoke('execute', {'request': request}) as String;

  /// Asks what became of [request] without sending it again.
  Future<String> resolve({required String request}) async =>
      await invoke('resolve', {'request': request}) as String;

  Future<String> prepareStatus({
    required String scope,
    required String entry,
  }) async =>
      await invoke('prepare_status', {'scope': scope, 'entry': entry}) as String;

  Future<String> searchConversation({
    required String session,
    required String query,
  }) async =>
      await invoke('search_conversation', {'session': session, 'query': query})
          as String;

  Future<Forwarding> forwardPort({
    required int remotePort,
    required int localPort,
  }) async {
    final value = await invoke('forward_port', {
      'remote_port': remotePort,
      'local_port': localPort,
    });
    return Forwarding.internal(bridge, nativeHandle(value, 'forwarding'));
  }

  Future<Forwarding> forwardService({
    required String source,
    required int localPort,
  }) async {
    final value = await invoke('forward_service', {
      'source': source,
      'local_port': localPort,
    });
    return Forwarding.internal(bridge, nativeHandle(value, 'forwarding'));
  }

  Future<Upload> uploadAttachment({required String upload}) async {
    final value = await invoke('upload_attachment', {'upload': upload});
    return Upload.internal(bridge, nativeHandle(value, 'upload'));
  }

  Future<Download> downloadAttachment({required String download}) async {
    final value = await invoke('download_attachment', {'download': download});
    return Download.internal(bridge, nativeHandle(value, 'download'));
  }

  Future<Download> downloadFile({required String download}) async {
    final value = await invoke('download_file', {'download': download});
    return Download.internal(bridge, nativeHandle(value, 'download'));
  }

  Future<Updates> watch() async {
    final value = await invoke('watch');
    return Updates.internal(bridge, nativeHandle(value, 'updates'));
  }

  Future<CommandUpdates> watchCommands({required String session}) async {
    final value = await invoke('watch_commands', {'session': session});
    return CommandUpdates.internal(bridge, nativeHandle(value, 'command_updates'));
  }

  Future<CommandDetail> openCommandDetail({required String reference}) async {
    final value = await invoke('open_command_detail', {'query': reference});
    return CommandDetail.internal(
      bridge,
      nativeHandle(value, 'command_detail'),
    );
  }

  Future<ConversationUpdates> watchConversation({
    required String session,
    bool referenceRows = false,
    bool recent = false,
  }) async {
    final value = await invoke('watch_conversation', {
      'session': session,
      if (referenceRows) 'reference_rows': true,
      if (recent) 'recent': true,
    });
    return ConversationUpdates.internal(
      bridge,
      nativeHandle(value, 'conversation_updates'),
    );
  }

  Future<void> refreshConversation({required String session}) async {
    await invoke('refresh_conversation', {'session': session});
  }

  Future<StatusUpdates> watchStatus({required String scope}) async {
    final value = await invoke('watch_status', {'scope': scope});
    return StatusUpdates.internal(bridge, nativeHandle(value, 'status_updates'));
  }

  Future<TopicUpdates> watchTopic({
    required String topic,
    Object? data,
  }) async {
    final value = await invoke('watch_topic', {
      'topic': topic,
      if (data != null) 'data': data,
    });
    return TopicUpdates.internal(
      bridge,
      nativeHandle(value, 'topic_updates'),
    );
  }

  Future<UsageUpdates> watchUsage({required String query}) async {
    final value = await invoke('watch_usage', {'query': query});
    return UsageUpdates.internal(bridge, nativeHandle(value, 'usage_updates'));
  }
}

extension ConnectionSnapshotSeed on Connection {
  /// Installs a locally cached snapshot before [watch] connects so the native
  /// Client can attempt cursor-based incremental resume (`node_resume`).
  Future<void> seedSnapshot(Map<String, dynamic> snapshot) async {
    if (snapshot.isEmpty) return;
    try {
      await invoke('seed_snapshot', {'snapshot': snapshot});
    } catch (_) {
      // Test doubles or older native builds fall back cleanly to full sync.
    }
  }
}

class Updates extends NativeHandle {
  Updates.internal(super.bridge, super.handle);

  Future<void> close() => closeNative();

  Future<String> next() => nextObservationView(this);
}

class TaskAdmission extends NativeHandle {
  TaskAdmission.internal(super.bridge, super.handle, this.request);
  final String request;

  Future<Map<String, dynamic>> next() async =>
      await nextValue() as Map<String, dynamic>;
}
