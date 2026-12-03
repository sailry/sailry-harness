import 'dart:math';

import 'package:flutter/material.dart';

import '../../../l10n/strings.dart';
import '../../../runtime/json.dart';
import '../../../ui/bot_avatar.dart';
import '../../../ui/bot_portraits.g.dart';
import '../../../ui/kit.dart';
import '../../../ui/theme.dart';
import 'model_controls.dart';

/// Narrow-screen bottom sheet for creating or configuring a Bot (role profile).
class RoleEditorSheet extends StatefulWidget {
  const RoleEditorSheet({
    super.key,
    required this.providers,
    required this.onSave,
    this.onDelete,
    this.initial,
    this.draftId,
  });

  final List<Map<String, dynamic>> providers;
  final Map<String, dynamic>? initial;
  final String? draftId;
  final Future<void> Function(Map<String, dynamic> role, int expectedRevision)
  onSave;
  final Future<void> Function(String id, int expectedRevision)? onDelete;

  @override
  State<RoleEditorSheet> createState() => _RoleEditorSheetState();
}

class _RoleEditorSheetState extends State<RoleEditorSheet> {
  late final String _id = _resolveInitialId();
  late final int _expectedRevision = number(
    widget.initial?['revision'],
  ).toInt();
  late final TextEditingController _name = TextEditingController(
    text: text(widget.initial?['name']),
  );
  late final TextEditingController _description = TextEditingController(
    text: text(widget.initial?['description']),
  );
  late final TextEditingController _instructions = TextEditingController(
    text: text(widget.initial?['instructions']),
  );
  late String _portrait = _initialPortrait();
  late Map<String, dynamic>? _model = _initialModel();
  bool _saving = false;
  String? _error;

  Map<String, dynamic>? _initialModel() {
    final model = object(widget.initial?['model']);
    final pid = text(model['provider']);
    final mid = text(model['model']);
    if (pid.isEmpty || mid.isEmpty) return null;
    return Map<String, dynamic>.from(model);
  }

  String _modelDisplayLabel(BuildContext context) {
    final m = _model;
    if (m == null) return context.tr('roleInheritModel');
    final pid = text(m['provider']);
    final mid = text(m['model']);
    final provider = widget.providers.where((p) => p['id'] == pid).firstOrNull;
    final def = objects(
      provider?['models'],
    ).where((item) => item['id'] == mid).firstOrNull;
    return '${text(def?['display_name'], mid)}${modelSpeedSuffix(m, context.tr)}';
  }

  Future<void> _pickModel() async {
    final choice = await showAppSheet<Map<String, dynamic>>(
      context,
      context.tr('modelPicker'),
      scroll: false,
      child: ModelChoices(
        providers: widget.providers,
        selection: _model ?? const {},
        inheritLabel: context.tr('roleInheritModel'),
      ),
    );
    if (choice == null || !mounted) return;
    setState(() {
      if (text(choice['model']).isEmpty) {
        _model = null;
      } else {
        final features = object(choice['features']);
        _model = {
          'provider': choice['provider'],
          'model': choice['model'],
          'effort': choice['effort'],
          if (features.isNotEmpty) 'features': features,
        };
      }
    });
  }

  String _resolveInitialId() {
    final existing = text(widget.initial?['id']);
    if (existing.isNotEmpty) return existing;
    if (widget.draftId != null && widget.draftId!.isNotEmpty) {
      return widget.draftId!;
    }
    return _newUuidV4();
  }

  String _initialPortrait() {
    final icon = text(object(widget.initial?['appearance'])['icon']);
    return icon.isEmpty ? BotAvatar.forIdentity(_id) : icon;
  }

  static String _newUuidV4() {
    final rng = Random.secure();
    final bytes = List<int>.generate(16, (_) => rng.nextInt(256));
    bytes[6] = (bytes[6] & 0x0f) | 0x40;
    bytes[8] = (bytes[8] & 0x3f) | 0x80;
    String hex(int start, int end) => [
      for (var i = start; i < end; i++)
        bytes[i].toRadixString(16).padLeft(2, '0'),
    ].join();
    return '${hex(0, 4)}-${hex(4, 6)}-${hex(6, 8)}-${hex(8, 10)}-${hex(10, 16)}';
  }

  String _slug(String value) {
    final cleaned = value
        .trim()
        .toLowerCase()
        .replaceAll(RegExp(r'[^a-z0-9]+'), '-')
        .replaceAll(RegExp(r'^-+|-+$'), '');
    if (cleaned.isEmpty) return 'bot-${_id.substring(0, 8)}';
    if (!RegExp(r'^[a-z]').hasMatch(cleaned)) return 'bot-$cleaned';
    return cleaned;
  }

  bool get _hasModels => widget.providers.any(
    (p) => p['enabled'] == true && objects(p['models']).isNotEmpty,
  );

  bool get _canSave => !_saving && _name.text.trim().isNotEmpty;

  @override
  void dispose() {
    _name.dispose();
    _description.dispose();
    _instructions.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (!_canSave) return;
    setState(() {
      _saving = true;
      _error = null;
    });
    final existingSkills = (widget.initial?['skills'] as List? ?? const [])
        .whereType<String>()
        .toList();
    final payload = <String, dynamic>{
      'id': _id,
      'revision': _expectedRevision,
      'key': text(widget.initial?['key']).isNotEmpty
          ? text(widget.initial?['key'])
          : _slug(_name.text),
      'name': _name.text.trim(),
      'appearance': {
        'color': 'blue',
        ...object(widget.initial?['appearance']),
        'icon': _portrait,
      },
      'description': _description.text.trim(),
      'read_only': widget.initial?['read_only'] == true,
      'model': _model,
      'max_turns': widget.initial?['max_turns'],
      'skills': existingSkills,
      if (widget.initial?.containsKey('tools') == true)
        'tools': widget.initial!['tools'],
      'instructions': _instructions.text.trim(),
    };
    try {
      await widget.onSave(payload, _expectedRevision);
      if (mounted) Navigator.of(context).pop(true);
    } catch (error) {
      if (mounted) {
        setState(() {
          _saving = false;
          _error = error.toString();
        });
      }
    }
  }

  Future<void> _delete() async {
    final onDelete = widget.onDelete;
    if (onDelete == null || _saving) return;
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      await onDelete(_id, _expectedRevision);
      if (mounted) Navigator.of(context).pop(true);
    } catch (error) {
      if (mounted) {
        setState(() {
          _saving = false;
          _error = error.toString();
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return SingleChildScrollView(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Center(child: BotAvatar(_portrait, size: 64, identity: _id)),
          const SizedBox(height: 10),
          SizedBox(
            height: 48,
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              itemCount: botPortraitIDs.length,
              separatorBuilder: (_, _) => const SizedBox(width: 8),
              itemBuilder: (context, index) {
                final id = botPortraitIDs[index];
                final chosen = id == _portrait;
                return GestureDetector(
                  key: ValueKey('role-portrait-$id'),
                  onTap: _saving ? null : () => setState(() => _portrait = id),
                  child: Container(
                    padding: const EdgeInsets.all(2),
                    decoration: BoxDecoration(
                      shape: BoxShape.circle,
                      border: Border.all(
                        color: chosen ? colors.primary : Colors.transparent,
                        width: 2,
                      ),
                    ),
                    child: BotAvatar(id, size: 38, identity: id),
                  ),
                );
              },
            ),
          ),
          const SizedBox(height: 14),
          TextField(
            key: const ValueKey('role-name-input'),
            controller: _name,
            enabled: !_saving,
            onChanged: (_) => setState(() {}),
            decoration: InputDecoration(
              labelText: context.tr('roleName'),
              hintText: context.tr('roleNameHint'),
            ),
          ),
          const SizedBox(height: 12),
          TextField(
            key: const ValueKey('role-description-input'),
            controller: _description,
            enabled: !_saving,
            decoration: InputDecoration(
              labelText: context.tr('roleDescription'),
              hintText: context.tr('roleDescriptionHint'),
            ),
          ),
          const SizedBox(height: 12),
          TextField(
            key: const ValueKey('role-instructions-input'),
            controller: _instructions,
            enabled: !_saving,
            minLines: 2,
            maxLines: 5,
            decoration: InputDecoration(
              labelText: context.tr('roleInstructions'),
              hintText: context.tr('roleInstructionsHint'),
            ),
          ),
          if (_hasModels) ...[
            const SizedBox(height: 14),
            Material(
              color: colors.surfaceContainerHigh,
              borderRadius: BorderRadius.circular(14),
              clipBehavior: Clip.antiAlias,
              child: InkWell(
                key: const ValueKey('role-model-picker'),
                onTap: _saving ? null : _pickModel,
                child: Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 14,
                    vertical: 12,
                  ),
                  child: Row(
                    children: [
                      Text(
                        context.tr('roleDefaultModel'),
                        style: TextStyle(
                          fontSize: TypeScale.secondary,
                          color: colors.onSurfaceVariant,
                        ),
                      ),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Text(
                          _modelDisplayLabel(context),
                          textAlign: TextAlign.end,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            fontSize: TypeScale.body,
                            fontWeight: FontWeight.w500,
                            color: colors.onSurface,
                          ),
                        ),
                      ),
                      const SizedBox(width: 6),
                      AppIcon(
                        'chevron',
                        size: 14,
                        color: colors.onSurfaceVariant,
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ],
          if (_error != null) ...[
            const SizedBox(height: 8),
            Text(
              _error!,
              style: TextStyle(
                color: colors.error,
                fontSize: TypeScale.secondary,
              ),
            ),
          ],
          const SizedBox(height: 14),
          FilledButton(
            key: const ValueKey('role-save-button'),
            onPressed: _canSave ? _submit : null,
            child: Text(context.tr('save')),
          ),
          if (widget.initial != null && widget.onDelete != null) ...[
            const SizedBox(height: 10),
            OutlinedButton(
              key: const ValueKey('role-delete-button'),
              style: OutlinedButton.styleFrom(
                foregroundColor: colors.error,
                side: BorderSide(color: colors.error.withValues(alpha: .4)),
              ),
              onPressed: _saving ? null : _delete,
              child: Text(context.tr('delete')),
            ),
          ],
        ],
      ),
    );
  }
}
