import React, { createRef } from "react";
import { createRoot } from "react-dom/client";
import { flushSync } from "react-dom";
import {
  createDefaultAvatarDefinition,
  resolveAvatarAnimationFrame,
} from "@oneworks/avatar";
import { Avatar } from "@oneworks/avatar-react/renderer";
import "@oneworks/avatar-react/renderer.css";
import {
  getAvatarEntityPresetScene,
  getAvatarEntityPresetFaceStyle,
} from "upstream/src/avatarEntityPresets";
import {
  AVATAR_ANIMATION_PRESETS,
  resolveAvatarAnimationPreset,
  createAvatarAnimationRuntimeClip,
} from "upstream/src/avatarAnimations";

import {
  AVATAR_BEAR_BREED_TEMPLATES,
  AVATAR_CAT_BREED_TEMPLATES,
  AVATAR_DOG_BREED_TEMPLATES,
  AVATAR_RABBIT_BREED_TEMPLATES,
  resolveAvatarBearBreedTemplate,
  resolveAvatarCatBreedTemplate,
  resolveAvatarDogBreedTemplate,
  resolveAvatarRabbitBreedTemplate,
} from "upstream/src/avatarBreedTemplates";
import {
  AVATAR_ANIMAL_BREED_TEMPLATES,
  resolveAvatarAnimalBreedTemplate,
} from "upstream/src/avatarSpeciesBreeds";

const breeds = {
  bear: [AVATAR_BEAR_BREED_TEMPLATES, resolveAvatarBearBreedTemplate],
  cat: [AVATAR_CAT_BREED_TEMPLATES, resolveAvatarCatBreedTemplate],
  dog: [AVATAR_DOG_BREED_TEMPLATES, resolveAvatarDogBreedTemplate],
  rabbit: [AVATAR_RABBIT_BREED_TEMPLATES, resolveAvatarRabbitBreedTemplate],
};
const root = createRoot(document.querySelector("#root"));
const controller = createRef();
let frameKey = 0;
const capture = async (definition, size, format) => {
  flushSync(() =>
    root.render(
      <Avatar
        key={++frameKey}
        ref={controller}
        definition={definition}
        interactive={false}
        style={{ width: 256, height: 256 }}
      />,
    ),
  );
  // The official renderer commits a changed definition in an effect.
  await new Promise((resolve) =>
    requestAnimationFrame(() => requestAnimationFrame(resolve)),
  );
  const blob = await controller.current.capture({
    background: "transparent",
    frame: "square",
    size,
    format,
  });
  return new Promise((resolve) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result.split(",")[1]);
    reader.readAsDataURL(blob);
  });
};

window.exportPortrait = async ({ preset, frames, frame_size }) => {
  const d = createDefaultAvatarDefinition();
  const base = getAvatarEntityPresetScene(preset.species);
  const face = getAvatarEntityPresetFaceStyle(preset.species);
  if (!base || !face) throw Error("Unknown upstream preset " + preset.species);
  const [templates, resolveBreed] = breeds[preset.species] ?? [
    AVATAR_ANIMAL_BREED_TEMPLATES.filter((x) => x.species === preset.species),
    resolveAvatarAnimalBreedTemplate,
  ];
  const template = templates.find((x) => x.fixed.paletteId === preset.palette);
  if (!template) throw Error("Unknown OneWorks breed " + preset.palette);
  const look = resolveBreed(template, preset.seed);
  const definition = {
    ...d,
    metadata: {
      name: preset.name,
      generation: { version: 1, seed: preset.seed, fields: [] },
    },
    scene: {
      ...d.scene,
      appearance: {
        ...d.scene.appearance,
        paletteId: look.paletteId,
        coatPattern: look.coatPattern,
      },
      camera: { ...d.scene.camera, frame: "square", showFrameShadow: false },
      face,
      effects: {
        ...d.scene.effects,
        outline: base.avatarOutlineStyle,
        avatarShadow: base.avatarShadowStyle,
        showAvatarShadow: base.showAvatarShadow,
        showFaceShadow: base.showShadow,
        showOutline: base.showOutline,
      },
      entity: { preset: preset.species, parts: look.entityParts },
      decals: look.surfaceDecals ?? base.surfaceDecals,
      view: { ...base.viewState, positionX: 0, positionY: 10, scale: 1.4 },
      lighting: {
        azimuth: base.lightAzimuth,
        elevation: base.lightElevation,
        distance: base.lightDistance,
        gridDensity: base.gridDensity,
        enabled: base.showLight,
      },
    },
  };
  const idle = resolveAvatarAnimationPreset(
    AVATAR_ANIMATION_PRESETS.find((clip) => clip.id === "idle"),
    definition.scene.view,
    face,
  );
  const clip = createAvatarAnimationRuntimeClip(definition, idle);
  const svg = await capture(definition, 256, "svg");
  const png = await capture(definition, 256, "png");
  const motion = [];
  for (let i = 0; i < frames; i++) {
    const frame = resolveAvatarAnimationFrame(
      definition,
      clip,
      (clip.durationMs * i) / frames,
    );
    motion.push(
      await capture({ ...definition, scene: frame.scene }, frame_size, "png"),
    );
  }
  return { svg, png, motion };
};
