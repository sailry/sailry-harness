import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../features/conversations/live/links.dart';
import '../l10n/strings.dart';
import '../runtime/json.dart';
import '../runtime/session.dart';
import '../ui/kit.dart';
import '../ui/toast.dart';
import 'document_images.dart';
import 'image_preview.dart';
import 'markdown.dart';
import 'transfers.dart';

class AttachmentView extends StatefulWidget {
  const AttachmentView({
    super.key,
    required this.host,
    required this.attachment,
    this.image,
    this.session,
    this.documentSource,
  }) : worktree = null,
       path = null,
       version = null;

  const AttachmentView.file({
    super.key,
    required this.host,
    required this.worktree,
    required this.path,
    this.version,
  }) : attachment = null,
       image = null,
       session = null,
       documentSource = null;
  final HostConnection host;
  final Map<String, dynamic>? attachment;
  final Map<String, dynamic>? image;
  final String? session;
  final String? worktree;
  final String? path;
  final Object? version;
  final DocumentImageSource? documentSource;
  Object get _source => (
    host,
    worktree,
    path,
    version,
    documentSource?.identity,
    session,
    attachment?['id'],
    object(attachment?['spec'])['revision'],
    image?['entry'],
    image?['part'],
    image?['index'],
  );

  @override
  State<AttachmentView> createState() => _AttachmentViewState();
}

class _AttachmentViewState extends State<AttachmentView> {
  Uint8List? _bytes;
  bool _busy = false;
  String? _error;
  int _generation = 0;
  late bool _connected;
  var _cancellation = DownloadCancellation();

  Map<String, dynamic> get _spec => widget.path == null
      ? object(widget.attachment!['spec'])
      : {
          'name': widget.path!.split('/').last,
          'media_type': mediaType(widget.path!),
        };

  @override
  void initState() {
    super.initState();
    _connected = widget.host.connected;
    widget.host.addListener(_hostChanged);
    if (_isImage) _load();
  }

  bool get _isImage =>
      widget.image != null ||
      widget.path != null ||
      (_spec['media_type'] as String? ?? '').startsWith('image/');

  void _hostChanged() {
    final connected = widget.host.connected;
    if (connected == _connected) return;
    final reconnected = !_connected && connected;
    setState(() => _connected = connected);
    if (reconnected && _isImage) _load();
  }

  @override
  void didUpdateWidget(covariant AttachmentView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.host != widget.host) {
      oldWidget.host.removeListener(_hostChanged);
      widget.host.addListener(_hostChanged);
      _connected = widget.host.connected;
    }
    if (oldWidget._source != widget._source) {
      _cancellation.cancel();
      _cancellation = DownloadCancellation();
      _generation++;
      _bytes = null;
      _error = null;
      _busy = false;
      if (_isImage) _load();
    }
  }

  @override
  void dispose() {
    _cancellation.cancel();
    widget.host.removeListener(_hostChanged);
    super.dispose();
  }

  Future<void> _load() async {
    if (_busy || _bytes != null || !widget.host.connected) return;
    final generation = _generation;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final bytes = widget.path != null
          ? await downloadFile(
              widget.host,
              widget.worktree!,
              widget.path!,
              cancellation: _cancellation,
            )
          : await downloadAttachment(
              widget.host,
              widget.attachment!,
              image: widget.image,
              session: widget.session,
              cancellation: _cancellation,
            );
      if (!mounted || generation != _generation) return;
      setState(() => _bytes = bytes);
    } catch (_) {
      if (mounted && generation == _generation) {
        setState(() => _error = context.tr('conversationDownloadFailed'));
      }
    } finally {
      if (mounted && generation == _generation) setState(() => _busy = false);
    }
  }

  Future<void> _open() async {
    if (_busy) return;
    final source = widget._source;
    await _load();
    if (!mounted || _bytes == null || widget._source != source) return;
    final bytes = _bytes!;
    final spec = _spec;
    final mime = spec['media_type'] as String? ?? '';
    final name = spec['name'] as String? ?? 'attachment.bin';
    if (_isImage) {
      await showImagePreview(
        context,
        mime == 'image/svg+xml' ? null : MemoryImage(bytes),
        svg: mime == 'image/svg+xml' ? bytes : null,
        name: name,
        save: () => saveContent(bytes, name, mime),
      );
      return;
    }
    await showAppSheet(
      context,
      name,
      child: _AttachmentDocument(
        bytes: bytes,
        name: name,
        mime: mime,
        source: widget.documentSource,
        onOpenLink: ConversationLinks(
          widget.host,
          text(spec['worktree']),
          session: widget.session,
        ).openUri,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final spec = _spec;
    final name =
        spec['name'] as String? ?? context.tr('conversationAttachment');
    final bytes = _bytes;
    return LoadingOverlay(
      loading: _busy,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (!_isImage || (_bytes == null && !_busy && _error == null))
            OutlinedButton(
              onPressed: _busy || !widget.host.connected && _bytes == null
                  ? null
                  : _open,
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const AppIcon('file', size: 15),
                  const SizedBox(width: 6),
                  Flexible(child: Text(name, overflow: TextOverflow.ellipsis)),
                ],
              ),
            ),
          if (_isImage && _busy)
            const SizedBox(height: 96, width: double.infinity),
          if (bytes != null && _isImage)
            imageBytes(
              bytes,
              spec['media_type'] as String? ?? '',
              name: name,
              save: () =>
                  saveContent(bytes, name, spec['media_type'] as String? ?? ''),
            ),
          if (_error != null && _isImage) Text(name),
          if (_error != null)
            Row(
              children: [
                Flexible(
                  child: Text(
                    _error!,
                    style: TextStyle(
                      color: Theme.of(context).colorScheme.error,
                    ),
                  ),
                ),
                TextButton(
                  onPressed: _busy || !widget.host.connected ? null : _load,
                  child: Text(context.tr('retry')),
                ),
              ],
            ),
        ],
      ),
    );
  }
}

class _AttachmentDocument extends StatefulWidget {
  const _AttachmentDocument({
    required this.bytes,
    required this.name,
    required this.mime,
    required this.source,
    required this.onOpenLink,
  });
  final Future<void> Function(BuildContext, Uri) onOpenLink;
  final Uint8List bytes;
  final String name;
  final String mime;
  final DocumentImageSource? source;

  @override
  State<_AttachmentDocument> createState() => _AttachmentDocumentState();
}

class _AttachmentDocumentState extends State<_AttachmentDocument> {
  late final _images = DocumentImages(widget.source);

  @override
  void dispose() {
    _images.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Column(
    mainAxisSize: MainAxisSize.min,
    children: [
      if (widget.mime.toLowerCase() == 'text/markdown')
        MarkdownContent(
          utf8.decode(widget.bytes, allowMalformed: true),
          imageBuilder: _images.image,
          onOpenLink: widget.onOpenLink,
        )
      else if (widget.mime.startsWith('text/') ||
          widget.mime == 'application/json')
        SelectableText(utf8.decode(widget.bytes, allowMalformed: true)),
      const SizedBox(height: 12),
      FilledButton(
        onPressed: () async {
          try {
            await saveContent(widget.bytes, widget.name, widget.mime);
          } catch (_) {
            if (context.mounted) {
              showToast(context, context.tr('fileSaveFailed'));
            }
          }
        },
        child: Text(context.tr('save')),
      ),
    ],
  );
}
