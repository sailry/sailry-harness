import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:drift/drift.dart';
import 'package:drift_flutter/drift_flutter.dart';

/// Eviction tier for cached entries in [LocalStore].
enum CacheTier { metadata, detail, transcript }

/// Classifies a cache [key] into its eviction tier so large transcripts never
/// evict lightweight host views, previews, settings, or boards.
CacheTier classifyCacheKey(String key) {
  if (key == 'address' ||
      key.endsWith('/address') ||
      key == 'view' ||
      key.endsWith('/view') ||
      key == 'previews' ||
      key.endsWith('/previews') ||
      key.startsWith('settings/') ||
      key.contains('/settings/') ||
      key == 'assistant/board' ||
      key.endsWith('/assistant/board') ||
      key.contains('/assistant/board/')) {
    return CacheTier.metadata;
  }
  if (key.startsWith('assistant/task_report/') ||
      key.contains('/assistant/task_report/') ||
      key.startsWith('detail/') ||
      key.contains('/detail/')) {
    return CacheTier.detail;
  }
  return CacheTier.transcript;
}

/// Mobile's local database: the last views received from hosts and a
/// full-text index of the messages seen in them.
///
/// It holds projections the Client already delivered, never authoritative
/// state, so any of it can be dropped and observed again. Each host's rows
/// share a scope prefix that is removed when the host is forgotten or access
/// to it ends.
///
/// The schema is two tables, so it is declared in SQL rather than through
/// drift's code generator; readers subscribe to [searchChanges] instead of
/// generated stream queries.
class LocalStore extends GeneratedDatabase {
  LocalStore(super.executor);

  /// Opens `local.sqlite` in [directory] on drift's background isolate.
  factory LocalStore.open(String directory) => LocalStore(
    driftDatabase(
      name: 'local',
      native: DriftNativeOptions(
        databaseDirectory: () async => Directory(directory),
      ),
    ),
  );

  static const _entries = 'entries';
  static const _search = 'message_search';
  int? _indexTextSinceTrim;

  @override
  Iterable<TableInfo<Table, Object?>> get allTables => const [];

  @override
  int get schemaVersion => 1;

  @override
  MigrationStrategy get migration => MigrationStrategy(
    onCreate: (_) async {
      await customStatement('''
        CREATE TABLE $_entries (
          key TEXT NOT NULL PRIMARY KEY,
          value TEXT NOT NULL,
          size INTEGER NOT NULL,
          touched_ms INTEGER NOT NULL
        ) WITHOUT ROWID''');
      await customStatement(
        'CREATE INDEX entries_touched ON $_entries (touched_ms)',
      );
      // Trigram tokens match any substring of three or more characters,
      // which also covers Chinese and other text without word separators.
      await customStatement('''
        CREATE VIRTUAL TABLE $_search USING fts5(
          scope UNINDEXED,
          session UNINDEXED,
          source UNINDEXED,
          body,
          tokenize = 'trigram'
        )''');
    },
  );

  /// Emits after the search index changes.
  Stream<void> get searchChanges =>
      tableUpdates(TableUpdateQuery.onTableName(_search));

  Future<String?> value(String key) async {
    final rows = await customSelect(
      'SELECT value FROM $_entries WHERE key = ?',
      variables: [Variable.withString(key)],
    ).get();
    return rows.firstOrNull?.read<String>('value');
  }

  /// Stores each value under its key in one transaction.
  Future<void> write(Map<String, String> values) async {
    if (values.isEmpty) return;
    final now = DateTime.now().millisecondsSinceEpoch;
    await transaction(() async {
      for (final MapEntry(:key, :value) in values.entries) {
        await customStatement(
          'INSERT INTO $_entries (key, value, size, touched_ms) '
          'VALUES (?, ?, ?, ?) ON CONFLICT (key) DO UPDATE SET '
          'value = excluded.value, size = excluded.size, '
          'touched_ms = excluded.touched_ms',
          [key, value, value.length, now],
        );
      }
    });
  }

  Future<List<String>> keys(String prefix) async {
    final rows = await customSelect(
      'SELECT key FROM $_entries WHERE key >= ? AND key < ?',
      variables: _range(prefix),
    ).get();
    return [for (final row in rows) row.read<String>('key')];
  }

  /// Discards an unreadable cached entry.
  Future<void> removeEntry(String key) async {
    await customStatement('DELETE FROM $_entries WHERE key = ?', [key]);
  }

  /// Every entry and indexed message under [prefix].
  Future<void> removeScope(String prefix) async {
    await transaction(() async {
      await customStatement(
        'DELETE FROM $_entries WHERE key >= ? AND key < ?',
        [for (final value in _range(prefix)) value.value],
      );
      await customStatement(
        'DELETE FROM $_search WHERE scope >= ? AND scope < ?',
        [for (final value in _range(prefix)) value.value],
      );
    });
    notifyUpdates({const TableUpdate(_search)});
  }

  static const _tieredMinBudget = 2 * 1024 * 1024;

  /// Removes the least recently written entries beyond [budget] characters.
  ///
  /// For production budgets (>= 2MB) or explicit [tierBudgets], each
  /// [CacheTier] is trimmed against its own quota (default 8MB metadata, 16MB
  /// detail, 40MB transcript at 64MB, scaled proportionally) so large
  /// transcripts cannot evict host views, previews, or settings.
  Future<void> trim(int budget, {Map<CacheTier, int>? tierBudgets}) async {
    final rows = await customSelect(
      'SELECT key, size FROM $_entries ORDER BY touched_ms DESC',
    ).get();
    final stale = <String>[];
    if (tierBudgets == null && budget < _tieredMinBudget) {
      var total = 0;
      for (final row in rows) {
        total += row.read<int>('size');
        if (total > budget) stale.add(row.read<String>('key'));
      }
    } else {
      final metadataBudget =
          tierBudgets?[CacheTier.metadata] ?? (budget * 8) ~/ 64;
      final detailBudget =
          tierBudgets?[CacheTier.detail] ?? (budget * 16) ~/ 64;
      final remaining = budget - metadataBudget - detailBudget;
      final transcriptBudget =
          tierBudgets?[CacheTier.transcript] ?? (remaining > 0 ? remaining : 0);
      final limits = <CacheTier, int>{
        CacheTier.metadata: metadataBudget,
        CacheTier.detail: detailBudget,
        CacheTier.transcript: transcriptBudget,
      };
      final totals = <CacheTier, int>{
        CacheTier.metadata: 0,
        CacheTier.detail: 0,
        CacheTier.transcript: 0,
      };
      for (final row in rows) {
        final key = row.read<String>('key');
        final tier = classifyCacheKey(key);
        final next = totals[tier]! + row.read<int>('size');
        totals[tier] = next;
        if (next > limits[tier]!) stale.add(key);
      }
    }
    if (stale.isEmpty) return;
    await transaction(() async {
      for (final key in stale) {
        await customStatement('DELETE FROM $_entries WHERE key = ?', [key]);
      }
    });
  }

  /// Replaces the indexed text [source] contributed for one session.
  Future<void> index(
    String scope,
    String session,
    String source,
    List<String> bodies, {
    required int budget,
  }) async {
    // Compact an existing index on its first write, then amortize the scan.
    final interval = budget ~/ 8;
    var pending = _indexTextSinceTrim ?? interval;
    await transaction(() async {
      await customStatement(
        'DELETE FROM $_search WHERE scope = ? AND session = ? AND source = ?',
        [scope, session, source],
      );
      for (final body in bodies) {
        if (body.trim().isEmpty) continue;
        await customStatement(
          'INSERT INTO $_search (scope, session, source, body) '
          'VALUES (?, ?, ?, ?)',
          [scope, session, source, body],
        );
        pending += body.length;
      }
      if (pending >= interval) {
        await customStatement(
          '''
          DELETE FROM $_search WHERE rowid <= (
            SELECT MAX(rowid) FROM (
              SELECT rowid, SUM(LENGTH(body)) OVER (ORDER BY rowid DESC) AS size
              FROM $_search
            ) WHERE size > ?
          )''',
          [budget],
        );
        pending = 0;
      }
    });
    _indexTextSinceTrim = pending;
    notifyUpdates({const TableUpdate(_search)});
  }

  /// One matching message per eligible session, newest index first.
  Future<List<({String session, String body})>> search(
    String query, {
    required String scope,
    required Set<String> sessions,
    int limit = 200,
  }) async {
    final needle = query.trim();
    if (needle.isEmpty || sessions.isEmpty) return const [];
    // Trigrams need three characters; shorter text scans with LIKE.
    final trigram = needle.runes.length >= 3;
    final predicate = trigram ? '$_search MATCH ?' : "body LIKE ? ESCAPE '\\'";
    final pattern = trigram
        ? 'body : "${needle.replaceAll('"', '""')}"'
        : '%${_escapeLike(needle)}%';
    // SQLite returns body from the row contributing MAX(rowid). Binding the
    // eligible IDs as one JSON value avoids a parameter per catalog row.
    final rows = await customSelect(
      'SELECT session, body, MAX(rowid) AS latest FROM $_search '
      'WHERE $predicate AND scope = ? '
      'AND session IN (SELECT value FROM json_each(?)) '
      'GROUP BY session ORDER BY latest DESC LIMIT ?',
      variables: [
        Variable.withString(pattern),
        Variable.withString(scope),
        Variable.withString(jsonEncode(sessions.toList())),
        Variable.withInt(limit),
      ],
    ).get();
    return [
      for (final row in rows)
        (session: row.read<String>('session'), body: row.read<String>('body')),
    ];
  }

  static List<Variable<String>> _range(String prefix) => [
    Variable.withString(prefix),
    Variable.withString('$prefix\u{10FFFF}'),
  ];

  static String _escapeLike(String value) => value
      .replaceAll('\\', '\\\\')
      .replaceAll('%', '\\%')
      .replaceAll('_', '\\_');
}
