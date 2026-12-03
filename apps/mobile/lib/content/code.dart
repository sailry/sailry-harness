import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:re_highlight/re_highlight.dart';
import 'package:re_highlight/languages/all.dart';
import 'package:re_highlight/languages/bash.dart';
import 'package:re_highlight/languages/c.dart';
import 'package:re_highlight/languages/cpp.dart';
import 'package:re_highlight/languages/csharp.dart';
import 'package:re_highlight/languages/css.dart';
import 'package:re_highlight/languages/dart.dart';
import 'package:re_highlight/languages/diff.dart';
import 'package:re_highlight/languages/dockerfile.dart';
import 'package:re_highlight/languages/go.dart';
import 'package:re_highlight/languages/graphql.dart';
import 'package:re_highlight/languages/ini.dart';
import 'package:re_highlight/languages/java.dart';
import 'package:re_highlight/languages/javascript.dart';
import 'package:re_highlight/languages/json.dart';
import 'package:re_highlight/languages/kotlin.dart';
import 'package:re_highlight/languages/lua.dart';
import 'package:re_highlight/languages/makefile.dart';
import 'package:re_highlight/languages/markdown.dart';
import 'package:re_highlight/languages/php.dart';
import 'package:re_highlight/languages/plaintext.dart';
import 'package:re_highlight/languages/python.dart';
import 'package:re_highlight/languages/ruby.dart';
import 'package:re_highlight/languages/rust.dart';
import 'package:re_highlight/languages/scss.dart';
import 'package:re_highlight/languages/shell.dart';
import 'package:re_highlight/languages/sql.dart';
import 'package:re_highlight/languages/swift.dart';
import 'package:re_highlight/languages/typescript.dart';
import 'package:re_highlight/languages/xml.dart';
import 'package:re_highlight/languages/yaml.dart';

import '../l10n/strings.dart';
import '../ui/kit.dart';
import '../ui/toast.dart';
import '../ui/theme.dart';

final _highlight = Highlight();
var _allLanguagesLoaded = false;

/// Common developer languages registered lazily one at a time so the first
/// rendered code block never instantiates all ~190 grammars on the UI thread.
final Map<String, Mode Function()> _commonLanguages = {
  'bash': () => langBash,
  'c': () => langC,
  'cpp': () => langCpp,
  'csharp': () => langCsharp,
  'css': () => langCss,
  'dart': () => langDart,
  'diff': () => langDiff,
  'dockerfile': () => langDockerfile,
  'go': () => langGo,
  'graphql': () => langGraphql,
  'ini': () => langIni,
  'java': () => langJava,
  'javascript': () => langJavascript,
  'json': () => langJson,
  'kotlin': () => langKotlin,
  'lua': () => langLua,
  'makefile': () => langMakefile,
  'markdown': () => langMarkdown,
  'php': () => langPhp,
  'plaintext': () => langPlaintext,
  'python': () => langPython,
  'ruby': () => langRuby,
  'rust': () => langRust,
  'scss': () => langScss,
  'shell': () => langShell,
  'sql': () => langSql,
  'swift': () => langSwift,
  'typescript': () => langTypescript,
  'xml': () => langXml,
  'yaml': () => langYaml,
};

const Map<String, String> _commonAliases = {
  'sh': 'bash',
  'zsh': 'bash',
  'h': 'c',
  'c++': 'cpp',
  'cc': 'cpp',
  'cxx': 'cpp',
  'h++': 'cpp',
  'hh': 'cpp',
  'hpp': 'cpp',
  'hxx': 'cpp',
  'cs': 'csharp',
  'c#': 'csharp',
  'patch': 'diff',
  'docker': 'dockerfile',
  'golang': 'go',
  'gql': 'graphql',
  'toml': 'ini',
  'jsp': 'java',
  'js': 'javascript',
  'jsx': 'javascript',
  'mjs': 'javascript',
  'cjs': 'javascript',
  'kt': 'kotlin',
  'kts': 'kotlin',
  'mk': 'makefile',
  'mak': 'makefile',
  'make': 'makefile',
  'md': 'markdown',
  'mkdown': 'markdown',
  'mkd': 'markdown',
  'txt': 'plaintext',
  'text': 'plaintext',
  'py': 'python',
  'gyp': 'python',
  'rb': 'ruby',
  'gemspec': 'ruby',
  'podspec': 'ruby',
  'rs': 'rust',
  'console': 'shell',
  'shellsession': 'shell',
  'ts': 'typescript',
  'tsx': 'typescript',
  'mts': 'typescript',
  'cts': 'typescript',
  'html': 'xml',
  'xhtml': 'xml',
  'rss': 'xml',
  'atom': 'xml',
  'xjb': 'xml',
  'xsd': 'xml',
  'xsl': 'xml',
  'plist': 'xml',
  'svg': 'xml',
  'yml': 'yaml',
};

const Map<String, List<String>> _companionLanguages = {
  'xml': ['css', 'javascript'],
  'markdown': ['xml'],
  'php': ['xml'],
};

bool _ensureLanguage(String language) {
  final normalized = language.toLowerCase();
  if (_highlight.getLanguage(normalized) != null) return true;
  final canonical = _commonAliases[normalized] ?? normalized;
  final loader = _commonLanguages[canonical];
  if (loader != null) {
    _highlight.registerLanguage(canonical, loader());
    for (final companion
        in _companionLanguages[canonical] ?? const <String>[]) {
      if (_highlight.getLanguage(companion) == null) {
        final companionLoader = _commonLanguages[companion];
        if (companionLoader != null) {
          _highlight.registerLanguage(companion, companionLoader());
        }
      }
    }
    return _highlight.getLanguage(normalized) != null;
  }
  if (!_allLanguagesLoaded) {
    _allLanguagesLoaded = true;
    _highlight.registerLanguages(builtinAllLanguages);
  }
  return _highlight.getLanguage(normalized) != null;
}

/// Highlighted blocks by language and text, so reopening a transcript or
/// rebuilding a block reuses the result instead of tokenizing again on the
/// UI thread. The oldest entries leave first past either bound.
final _highlighted = <(String, String), HighlightResult>{};
var _highlightedChars = 0;
const _highlightEntries = 128;
const _highlightChars = 512 * 1024;

HighlightResult _highlightCode(String code, String language) {
  final key = (language, code);
  final cached = _highlighted.remove(key);
  if (cached != null) return _highlighted[key] = cached;
  final result = _highlight.highlight(code: code, language: language);
  if (code.length > _highlightChars) return result;
  _highlighted[key] = result;
  _highlightedChars += code.length;
  while (_highlighted.length > _highlightEntries ||
      _highlightedChars > _highlightChars) {
    final oldest = _highlighted.keys.first;
    _highlighted.remove(oldest);
    _highlightedChars -= oldest.$2.length;
  }
  return result;
}

String languageFor(String path) {
  final name = path.split('/').last.toLowerCase();
  return switch (name.split('.').last) {
    'rs' => 'rust',
    'py' => 'python',
    'js' || 'jsx' || 'mjs' => 'javascript',
    'ts' || 'tsx' => 'typescript',
    'yml' => 'yaml',
    'sh' => 'bash',
    'md' => 'markdown',
    'h' => 'c',
    'hpp' || 'cc' => 'cpp',
    _ => name.contains('.') ? name.split('.').last : name,
  };
}

class CodeText extends StatefulWidget {
  const CodeText(this.text, {super.key, this.language, this.style});
  final String text;
  final String? language;
  final TextStyle? style;
  @override
  State<CodeText> createState() => _CodeTextState();
}

class _CodeTextState extends State<CodeText> {
  HighlightResult? _result;
  @override
  void initState() {
    super.initState();
    _parse();
  }

  @override
  void didUpdateWidget(CodeText oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.text != oldWidget.text ||
        widget.language != oldWidget.language) {
      _parse();
    }
  }

  void _parse() {
    _result = null;
    final language = widget.language;
    if (language != null && _ensureLanguage(language)) {
      _result = _highlightCode(widget.text, language);
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final style = TextStyle(
      fontFamily: 'monospace',
      fontSize: TypeScale.secondary,
      height: 1.6,
      color: colors.onSurface,
    ).merge(widget.style);
    final renderer = TextSpanRenderer(style, {
      'keyword': TextStyle(color: colors.secondary),
      'string': TextStyle(color: colors.tertiary),
      'number': TextStyle(color: colors.secondary),
      'comment': TextStyle(color: colors.onSurfaceVariant),
      'title': TextStyle(color: colors.primary, fontWeight: FontWeight.w600),
      'literal': TextStyle(color: colors.secondary),
      'built_in': TextStyle(color: colors.tertiary),
    });
    _result?.render(renderer);
    final span = renderer.span ?? TextSpan(text: widget.text, style: style);
    // Inside a message's selection area, plain text joins that selection.
    return SelectionContainer.maybeOf(context) != null
        ? Text.rich(span)
        : SelectableText.rich(span);
  }
}

/// Copies text and reports the outcome in a toast.
Future<void> copyText(BuildContext context, String text) async {
  var message = 'copied';
  try {
    await Clipboard.setData(ClipboardData(text: text));
  } catch (_) {
    message = 'copyFailed';
  }
  if (context.mounted) showToast(context, context.tr(message));
}

class CopyTextButton extends StatelessWidget {
  const CopyTextButton(this.text, {super.key, this.style});
  final String text;
  final ButtonStyle? style;
  @override
  Widget build(BuildContext context) => IconButton(
    tooltip: context.tr('copy'),
    style: style,
    icon: const AppIcon('copy', size: 16),
    onPressed: () => copyText(context, text),
  );
}

class CodeBlock extends StatelessWidget {
  const CodeBlock(
    this.text, {
    super.key,
    this.displayText,
    this.language,
    this.title,
    this.style,
  });
  final String text;
  final String? displayText;
  final String? language;
  final String? title;
  final TextStyle? style;
  @override
  Widget build(BuildContext context) => Surface(
    padding: EdgeInsets.zero,
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsets.only(left: 12),
          child: Row(
            children: [
              Expanded(
                child: Text(title ?? language ?? context.tr('codePlain')),
              ),
              CopyTextButton(text),
            ],
          ),
        ),
        const Divider(height: 1),
        ConstrainedBox(
          constraints: const BoxConstraints(maxHeight: 360),
          child: SingleChildScrollView(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              padding: const EdgeInsets.all(12),
              child: CodeText(
                displayText ?? text,
                language: language,
                style: style,
              ),
            ),
          ),
        ),
      ],
    ),
  );
}
