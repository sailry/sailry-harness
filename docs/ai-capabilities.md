# AI capabilities

A product chooses features when it builds a Node. A feature defines a stable
capability ID and an input/output contract. One or more channel drivers can
support the same feature. An authenticated user chooses one binding per
capability in **Settings → AI capabilities**. The **Models** page owns provider
accounts, authentication and endpoints.

## Assemble a feature and a driver

Use [the runnable SDK example](../sdk/native/node/api/ai_example_test.go) as a
starting point. It uses only the public Go API. Run it with
`go test ./sdk/native/node/api -run ExampleAIExtension`.

1. Add `api.AIProviderModule("documents", api.AIOCR)` to the Node assembly for
   an existing capability. For a new capability, use `api.AIExtension` with
   an application-specific ID such as `acme.extract`, a label and JSON Schemas
   for input and output. Give each capability a single owner.
2. Implement `api.AIAdapter` on a trusted native module or wrap a codec with
   `api.AIDriverModule`. The manifest lists supported IDs, suggested models and
   a JSON Schema for non-secret binding options. Register the driver alongside
   the feature. Its identity is `module:<module ID>`. Registering a driver
   alone does not expose a capability.
3. Register `modules/media/desktop.Register` once for the settings page.
   The Harness desktop preset already includes it. Each registered capability has one model
   picker. Add the provider and its models in **Models**. The picker uses the
   account and model together, and only includes enabled, unlocked candidates.
   A unique matching native adapter can supply the route for a configured
   model. Ambiguous adapter matches are skipped. Keep required custom options
   in the consuming application and validate them on the Node.
4. A native feature with an admitted user context can type-assert its module
   host to `api.AIHost` and call `RunAI`. For a new ID, supply a JSON value in
   `AIRequest.Input` and read `AIResult.Output`. The host checks both schemas.
   A custom capability does not automatically create an agent tool. Register
   a tool explicitly if a model should be able to invoke it.

Drivers are compiled Go extensions. Script packages cannot install a native
library, acquire a channel key or override the AI transport through a
manifest. A new native driver requires rebuilding the downstream product.
It needs no Harness source changes for a supported transport.

For example, an OCR driver can declare `Capabilities: []api.AICapability{api.AIOCR}`
and `Models: map[api.AICapability][]string{api.AIOCR: {"vendor/scan-v1"}}`.
Register it with `api.AIDriverModule` and enable the OCR capability once.
Adding the same model ID to an account makes it selectable for OCR. The
driver handles the vendor's payload and response format. OpenAI-compatible
vision models can use the built-in OCR route without an additional driver.

The built-in embedding request accepts 1 to 128 UTF-8 strings in
`AIRequest.Texts`, totaling at most 1 MiB. `AIResult.Vectors` returns one
finite float vector per input. Extract text or run OCR before indexing PDF
pages. The consumer supplies `AIRequest.Dimension` when it needs a specific
embedding width. Selecting a model never grants background upload permission. A product
that indexes documents must configure consent and a fixed index width in its
own workflow. The default desktop preset registers knowledge citations only.
Add `knowledgedesktop.Settings()` to mount the optional collection manager.

## Execution and privacy

The host sends each request to one selected adapter. `PrepareAI` returns a
relative path, content type and body. The Node adds authentication, sends one
bounded POST under the configured API root, and gives the response body and
content type to `DecodeAI`. Do not retain input, perform independent network
I/O, or store secrets in `Options`. Use the provider credential store. The
current adapter transport is bounded by the protocol frame limit. Streaming
transports, multipart reference editing, and downloads from other hosts
require separate support. Video adapters may return a job ID. Generation then
polls that ID and preserves it on interruption.

The control commands are `read_ai_settings`, `save_ai_settings` and
`run_ai`. Save only the revision and bindings. Capabilities, schemas and
drivers are read-only descriptors. Send a complete bindings map, preserving
unrelated entries. A changed account or provider revision requires selection
again. Pin a multi-step operation with `ExpectedRevision`. Media data from
`run_ai` stays out of the durable command ledger. Use `decide` for typed
decision requests. A decision cannot grant tool permissions.

| Capability | Routing |
| --- | --- |
| Vision, image generation, video generation | With the built-in driver, an explicit media assignment wins. Otherwise the conversation model must advertise support. A selected extension takes precedence over the built-in route. |
| OCR | Uses an explicit binding. PDF pages with an existing text layer do not need OCR. Indexing requires separate background consent. |
| Transcription and synthesis | Microphone input requires transcription. Voice chat also needs synthesis or a previously assigned read-aloud model. |
| Embedding | Indexing needs a dimension and background consent. The user, binding and channel revision identify the vector space. Keyword search stays local. |
| Reranking | Explicit API call with a query and documents. Enabling the driver alone never uploads search results. |
| Decision | Typed questions and validated answers. Plugin-initiated cloud decisions require opt-in. |
| Application-defined | Explicit driver, binding and schema-checked JSON values. |

The built-in API adapters cover OpenAI-compatible endpoints and Gemini.
Configure compatible vendors as provider accounts in **Models**. Check
capability support on the selected account. Legacy native providers and explicitly compiled engines
retain their own contracts. The default build ships no ONNX or llama.cpp
engine. Existing local settings and files are not deleted.

Audio is a media format shared by speech and music. Audio input describes
the model's ability to receive sound. Dictation uses transcription to produce
text. The native `GenerateMusic` method selects a music model separately
from spoken synthesis. Managed providers may advertise both purposes.

## Shared composer

Project sessions and mounted Bot conversations use the same composer. Its
existing above, top and toolbar slots remain available. End controls occupy
the space between model selection and send. Register them per window in
`sdk/desktop/native.Assembly`. The preset includes both through
`modules/speech/desktop.Register`.

```go
func configure(a *native.Assembly) {
    a.SetComposerEndControl(native.DictationControl())
    a.SetComposerEndControl(native.ComposerEndControl{ID: native.VoiceChatControlID})
}
```

In a blank assembly, register the speech module before applying these overrides.
The example keeps dictation and removes voice chat. A renderer with an
existing ID replaces the control in place. A nil renderer removes it.
The renderer gets the current control state and a `Dictate` callback. Keep
neither the UI context nor UI elements across frames. Removing both controls
also hides the microphone settings in that window.

Dictation inserts text at the original caret only while the draft and
conversation still match. Voice chat uses an existing idle local conversation
and the normal agent submission, approval and cancellation flows. The
`sdk/voicechat` package also accepts a host-supplied realtime provider.
The desktop preset uses the composed speech-to-text, agent and
text-to-speech path. `sdk/audio` supplies device access and playback.

## Inspect registration

Start the host with `SAILRY_EVENT_DIR` pointing to a private directory. Query
the captured registry with the Harness CLI.

```sh
harness event --scope node --kind capability "$SAILRY_EVENT_DIR"
harness event --scope node --kind driver --name acme.extract "$SAILRY_EVENT_DIR"
harness event source --kind provider --name AIAdapter ./cmd/my-host
```

The registry contains module ownership and registered extension routes.
Use `read_ai_settings` for the current user's actual bindings and the
available built-in and extension drivers. Audio, images, API credentials and
user prompts do not travel over the registration event bus.
