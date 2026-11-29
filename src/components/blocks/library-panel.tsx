import { createSignal, createEffect, onMount, onCleanup } from "@krate/runtime";
import { openFile, saveFile } from "@krate/app/dialog";
import {
  Songs,
  SetSongMeta,
  AddSongTag,
  RemoveSongTag,
  AllTags,
  Playlists,
  CreatePlaylist,
  RenamePlaylist,
  DeletePlaylist,
  AddToPlaylist,
  MoveInPlaylist,
  RescanLibrary,
  Thumbnail,
  ImportFiles,
  LibraryRevision,
  ImportState,
} from "../../../api/library.go";
import { RemoveSongsFromPlaylist, MoveSongsToPlaylist, EditSongs, DeleteSongs } from "../../../api/librarybulk.go";
import { PlayerOpen, PlayerPlay, PlayerStream } from "../../../api/player.go";
import { Menu, type MenuItem } from "../ui/menu";
import { Select } from "../ui/select";
import { FoldButton } from "../ui/fold-button";
import { Notice } from "../ui/notice";
import { formatDurationMs } from "../../lib/format";
import { askConfirm, askForm, askText } from "../../lib/modal";
import { splitTags, tagChanges } from "../../lib/tags";
import { setQueue } from "../../lib/queue";
import { takenName } from "../../lib/names";
import { LiveText } from "../ui/live-text";
import {
  nameSongs,
  nothingPicked,
  pickAll,
  pickClick,
  pickKeep,
  pickOne,
  pickStep,
  pickedInOrder,
  type Picked,
  binName,
} from "../../lib/selection";
import { pressedCommand } from "../../lib/keymap";
import { Instruments, QueueSeparation } from "../../../api/instruments.go";
import { CancelSongPack, DismissSongPack, ExportSongPack, ImportSongPack, PackStream } from "../../../api/packs.go";
import { packDefaultName, packText } from "../../lib/pack-model";
import { panelShown } from "../../lib/workspace";
import { handleError, onRefresh, logFailure, startAudioForUser } from "../../lib/service";
import { currentPrefs, subscribePrefs } from "../../lib/prefs";
import { AudioStream } from "../../../api/audio.go";
import type { ImportProgress, Playlist, Song, TagCount } from "../../lib/types";

const emptyImport: ImportProgress = { running: false, total: 0, done: 0, current: "", errors: [] };

export function LibraryPanel() {
  const [songs, setSongs] = createSignal<Song[]>([]);
  const [tags, setTags] = createSignal<TagCount[]>([]);
  const [playlists, setPlaylists] = createSignal<Playlist[]>([]);
  const [text, setText] = createSignal("");
  const [tag, setTag] = createSignal("");
  const [playlistId, setPlaylistId] = createSignal(0);
  const [sort, setSort] = createSignal("added");
  const [revision, setRevision] = createSignal(0);
  const [picked, setPicked] = createSignal<Picked>(nothingPicked());
  const [loadedId, setLoadedId] = createSignal(0);
  const [loadingId, setLoadingId] = createSignal(0);
  const [thumbs, setThumbs] = createSignal<Record<number, string>>({});
  const [error, setError] = createSignal("");
  const [info, setInfo] = createSignal("");
  const [importing, setImporting] = createSignal<ImportProgress>(emptyImport);
  const [packBusy, setPackBusy] = createSignal(false);
  const [packLine, setPackLine] = createSignal("");
  const [packTone, setPackTone] = createSignal("info");
  createEffect(() => {
    const status = PackStream();
    if (!status) return;
    setPackBusy(status.running);
    setPackLine(packText(status));
    setPackTone(status.error ? "bad" : status.notes && status.notes.length > 0 ? "warn" : "info");
  });
  const [ready, setReady] = createSignal(false);
  const [artwork, setArtwork] = createSignal(true);
  const [menuOpen, setMenuOpen] = createSignal(false);
  const [menuX, setMenuX] = createSignal(0);
  const [menuY, setMenuY] = createSignal(0);
  const [menuList, setMenuList] = createSignal<MenuItem[]>([]);
  const requested: Record<number, boolean> = {};

  createEffect(() => {
    const next = LibraryRevision();
    if (next !== undefined) setRevision(next);
  });
  createEffect(() => {
    const next = ImportState();
    if (next) setImporting(next);
  });
  createEffect(() => {
    const p = PlayerStream();
    setLoadedId(p && p.loaded ? p.songId : 0);
  });

  async function load() {
    try {
      const query = { text: text(), tag: tag(), playlistId: playlistId(), sort: sort() };
      const list = await Songs(query);
      setSongs(list);
      setQueue(list.map((x) => x.id));
      setReady(true);
      setTags(await AllTags());
      setPlaylists(await Playlists());
    } catch (e) {
      logFailure("library load failed", e);
      handleError(e, setError);
    }
  }

  createEffect(() => {
    text();
    tag();
    playlistId();
    sort();
    revision();
    load();
  });

  createEffect(() => {
    songs().forEach((s) => {
      if (!s.thumb || requested[s.id]) return;
      requested[s.id] = true;
      Thumbnail(s.id)
        .then((url) => {
          if (url) setThumbs((m) => ({ ...m, [s.id]: url }));
        })
        .catch(() => undefined);
    });
  });

  createEffect(() => {
    const order = songs().map((x) => x.id);
    const kept = pickKeep(picked(), order);
    if (kept !== picked()) setPicked(kept);
  });

  onMount(() => {
    let appliedSort = "";
    onCleanup(
      subscribePrefs((p) => {
        setArtwork(p.artwork);
        if (p.librarySort !== appliedSort) {
          appliedSort = p.librarySort;
          setSort(p.librarySort);
        }
      }),
    );
    load();
    const off = onRefresh(() => {
      void load();
    });
    onCleanup(off);
    const onKey = (e: KeyboardEvent) => {
      if (!panelShown("library")) return;
      const hit = pressedCommand(e, "workspace", "library");
      if (hit) runLibraryKey(hit.id.split(".")[1]);
    };
    window.addEventListener("keydown", onKey);
    onCleanup(() => window.removeEventListener("keydown", onKey));
  });

  const shownOrder = () => songs().map((x) => x.id);

  function selectedSong(): Song | undefined {
    return songs().find((x) => x.id === picked().focus && picked().ids.includes(x.id));
  }

  function chosenIds(): number[] {
    return pickedInOrder(picked(), shownOrder());
  }

  function chosenTitles(ids: number[]): string {
    return nameSongs(
      songs()
        .filter((x) => ids.includes(x.id))
        .map((x) => x.title),
    );
  }

  function countText(count: number): string {
    return count === 1 ? "1 song" : count + " songs";
  }

  function openSongs() {
    return playlists().filter((x) => x.id !== playlistId());
  }

  function addItems(ids: number[]): MenuItem[] {
    const items: MenuItem[] = openSongs().map((p) => ({
      label: "Add to " + p.name,
      onSelect: () => void addToList(p.id, ids),
    }));
    items.push({ label: "Add to a new playlist", onSelect: () => void addToNewList(ids) });
    return items;
  }

  function moveItems(ids: number[]): MenuItem[] {
    const items: MenuItem[] = openSongs().map((p) => ({
      label: "Move to " + p.name,
      onSelect: () => void moveToList(p.id, ids),
    }));
    items.push({ label: "Move to a new playlist", onSelect: () => void moveToNewList(ids) });
    return items;
  }

  function removeItems(ids: number[]): MenuItem[] {
    const items: MenuItem[] = [];
    if (playlistId())
      items.push({
        label: "Remove from this playlist",
        keys: "Delete",
        onSelect: () => void removeFromList(ids),
      });
    items.push({
      label: "Remove from library",
      keys: playlistId() ? undefined : "Delete",
      onSelect: () => void forget(ids),
    });
    items.push({
      label: (ids.length === 1 ? "Move file to " : "Move files to ") + binName(navigator.userAgent),
      keys: "Ctrl+Delete",
      tone: "danger",
      onSelect: () => void removeFiles(ids),
    });
    return items;
  }

  function songItems(): MenuItem[] {
    const ids = chosenIds();
    if (ids.length === 0) return [];
    const items: MenuItem[] =
      ids.length === 1
        ? [
            { label: "Load into the player", keys: "Enter", onSelect: () => loadSong(ids[0]) },
            { label: "Edit details", keys: "F2", onSelect: () => void edit(ids[0]) },
          ]
        : [{ label: "Edit " + countText(ids.length), keys: "F2", onSelect: () => void editMany(ids) }];
    items.push({ label: "", separator: true });
    items.push(...addItems(ids));
    items.push({
      label: ids.length === 1 ? "Split into instruments" : "Split " + countText(ids.length) + " into instruments",
      onSelect: () => void queueSplit(ids),
    });
    items.push({ label: "Export as a song pack", onSelect: () => void exportPack(ids) });
    if (playlistId()) {
      items.push({ label: "", separator: true });
      items.push(...moveItems(ids));
      if (ids.length === 1) {
        items.push({ label: "Move up", onSelect: () => void move(-1) });
        items.push({ label: "Move down", onSelect: () => void move(1) });
      }
    }
    items.push({ label: "", separator: true });
    items.push(...removeItems(ids));
    return items;
  }

  async function exportPack(ids: number[]) {
    await guard(async () => {
      const chosen = songs().filter((song) => ids.includes(song.id));
      const target = await saveFile({
        title: "Export a song pack",
        name: packDefaultName(chosen.map((song) => song.title)),
        filters: [{ name: "PracticeMusic song pack", patterns: ["*.pmsong"] }],
      });
      if (target) await ExportSongPack(ids, target);
    });
  }

  async function queueSplit(ids: number[]) {
    await guard(async () => {
      const state = await Instruments();
      const added = await QueueSeparation(ids, state.options);
      setInfo(
        added === 0
          ? "Nothing new to split."
          : "Added " + countText(added) + " to the separation queue. Watch it under Instruments in the mixer.",
      );
    });
  }

  function showMenu(items: MenuItem[], x: number, y: number) {
    setMenuList(items);
    setMenuX(x);
    setMenuY(y);
    setMenuOpen(true);
  }

  function openBulkMenu(e: MouseEvent, build: (ids: number[]) => MenuItem[]) {
    const box = (e.currentTarget as HTMLElement).getBoundingClientRect();
    e.stopPropagation();
    showMenu(build(chosenIds()), box.left, box.bottom + 2);
  }

  function openMenu(e: MouseEvent, id: number) {
    e.preventDefault();
    e.stopPropagation();
    if (!picked().ids.includes(id)) setPicked(pickOne(id));
    showMenu(songItems(), e.clientX, e.clientY);
  }

  function showRow(id: number) {
    document.querySelector('[data-song="' + id + '"]')?.scrollIntoView({ block: "nearest" });
  }

  function onListKey(e: KeyboardEvent) {
    const order = shownOrder();
    if (order.length === 0 || e.altKey) return;
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "a") {
      e.preventDefault();
      setPicked(pickAll(picked(), order));
      return;
    }
    if (e.ctrlKey || e.metaKey) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const next = pickStep(picked(), order, e.key === "ArrowDown" ? 1 : -1, e.shiftKey);
      setPicked(next);
      showRow(next.focus);
    } else if (e.key === "Enter" && selectedSong()) {
      e.preventDefault();
      loadSong(picked().focus);
    } else if (e.key === "Escape" && picked().ids.length > 1) {
      e.preventDefault();
      setPicked(pickOne(picked().focus));
    }
  }

  function focusSongs() {
    const list = songs();
    if (list.length === 0) return;
    if (!selectedSong()) setPicked(pickOne(list[0].id));
    (document.querySelector(".library-panel .song-list") as HTMLElement | null)?.focus();
  }

  function songMenuByKey() {
    const row = document.querySelector('[data-song="' + picked().focus + '"]');
    if (!row) return;
    row.scrollIntoView({ block: "nearest" });
    const box = row.getBoundingClientRect();
    showMenu(songItems(), box.left + 24, box.bottom);
  }

  function stepPlaylist(delta: number) {
    const ids = [0].concat(playlists().map((x) => x.id));
    const at = Math.max(0, ids.indexOf(playlistId()));
    setPlaylistId(ids[(at + delta + ids.length) % ids.length]);
  }

  function nextSort() {
    const order = ["added", "title", "artist", "duration"];
    setSort(order[(order.indexOf(sort()) + 1) % order.length]);
  }

  function runLibraryKey(name: string) {
    const actions: Record<string, () => void> = {
      all: () => {
        setPicked(pickAll(picked(), shownOrder()));
        focusSongs();
      },
      search: () => {
        const box = document.querySelector('.library-panel input[type="search"]') as HTMLInputElement | null;
        box?.focus();
        box?.select();
      },
      list: focusSongs,
      import: () => {
        if (!importing().running) void chooseFiles();
      },
      rescan: () => void rescan(),
      sort: nextSort,
      "list-previous": () => stepPlaylist(-1),
      "list-next": () => stepPlaylist(1),
      "list-new": () => void createList(),
      "list-rename": () => void renameList(),
      "list-delete": () => void deleteList(),
    };
    const onSong: Record<string, () => void> = {
      edit: () => void (picked().ids.length > 1 ? editMany(chosenIds()) : edit(picked().focus)),
      menu: songMenuByKey,
      up: () => void move(-1),
      down: () => void move(1),
      remove: () => void (playlistId() ? removeFromList(chosenIds()) : forget(chosenIds())),
      erase: () => void removeFiles(chosenIds()),
    };
    if (actions[name]) {
      actions[name]();
      return;
    }
    if (chosenIds().length === 0) {
      setInfo("Select a song first. Press J, then use the arrow keys.");
      return;
    }
    setInfo("");
    onSong[name]?.();
  }

  async function guard(action: () => Promise<unknown>) {
    setError("");
    try {
      await action();
    } catch (e) {
      logFailure("library action failed", e);
      handleError(e, setError);
    }
  }

  function loadSong(id: number) {
    setPicked(pickOne(id));
    setLoadingId(id);
    guard(async () => {
      await PlayerOpen(id);
      if (!currentPrefs().playOnLoad) return;
      if (!AudioStream()?.running) await startAudioForUser();
      await PlayerPlay();
    }).finally(() => setLoadingId(0));
  }

  async function edit(id: number) {
    setPicked(pickOne(id));
    const song = songs().find((x) => x.id === id);
    if (!song) return;
    const before = song.tags || [];
    const values = await askForm({
      title: "Edit song details",
      message: song.path,
      confirmLabel: "Save details",
      fields: [
        { key: "title", label: "Title", value: song.title, required: true },
        { key: "artist", label: "Artist", value: song.artist },
        { key: "album", label: "Album", value: song.album },
        { key: "tags", label: "Tags, separated by commas", value: before.join(", ") },
      ],
    });
    if (!values) return;
    const changes = tagChanges(before, splitTags(values.tags));
    await guard(async () => {
      await SetSongMeta(id, values.title, values.artist, values.album);
      for (const name of changes.removed) await RemoveSongTag(id, name);
      for (const name of changes.added) await AddSongTag(id, name);
    });
  }

  async function editMany(ids: number[]) {
    if (ids.length === 0) return;
    const values = await askForm({
      title: "Edit " + countText(ids.length),
      message: "Changes " + chosenTitles(ids) + ". Leave a box empty to keep what each song has.",
      confirmLabel: "Apply to " + countText(ids.length),
      fields: [
        { key: "artist", label: "Artist" },
        { key: "album", label: "Album" },
        { key: "add", label: "Add tags, separated by commas" },
        { key: "remove", label: "Remove tags, separated by commas" },
      ],
    });
    if (!values || !(values.artist || values.album || values.add || values.remove)) return;
    await guard(async () => {
      await EditSongs(ids, {
        artist: values.artist,
        album: values.album,
        addTags: splitTags(values.add),
        removeTags: splitTags(values.remove),
      });
      setInfo("Updated " + countText(ids.length) + ".");
    });
  }

  async function chooseFiles() {
    const target = playlistId();
    await guard(async () => {
      const files = await openFile({
        title: "Import songs",
        multiple: true,
        filters: [
          {
            name: "Audio, video and song packs",
            patterns: [
              "*.pmsong",
              "*.mp3",
              "*.m4a",
              "*.aac",
              "*.flac",
              "*.wav",
              "*.ogg",
              "*.opus",
              "*.mp4",
              "*.mkv",
              "*.webm",
              "*.mov",
            ],
          },
        ],
      });
      if (!files || files.length === 0) return;
      const pack = files.find((file) => file.toLowerCase().endsWith(".pmsong"));
      if (pack) {
        if (files.length > 1) setInfo("Song packs are opened one at a time, so only the first pack was opened.");
        await ImportSongPack(pack);
        return;
      }
      await ImportFiles(files, target);
    });
  }

  async function rescan() {
    await guard(async () => {
      const res = await RescanLibrary();
      setInfo(
        "Scan finished: " + res.added.length + " added, " + res.updated + " updated, " + res.removed + " removed.",
      );
    });
  }

  async function removeFiles(ids: number[]) {
    if (ids.length === 0) return;
    const bin = binName(navigator.userAgent);
    const sure = await askConfirm({
      title: ids.length === 1 ? "Move file to " + bin : "Move " + ids.length + " files to " + bin,
      message:
        "Move " +
        (ids.length === 1 ? "the file for " : "the files for ") +
        chosenTitles(ids) +
        " to the " +
        bin +
        " and remove " +
        (ids.length === 1 ? "it" : "them") +
        " from the library? You can restore " +
        (ids.length === 1 ? "the file" : "the files") +
        " from there.",
      confirmLabel: "Move to " + bin,
      danger: true,
    });
    if (!sure) return;
    await guard(async () => {
      const result = await DeleteSongs(ids, true);
      if (result.failed.length > 0)
        setError("Some files could not be moved to the " + bin + ": " + result.failed.join("; "));
      else if (ids.length > 1) setInfo("Moved " + countText(result.removed) + " to the " + bin + ".");
    });
  }

  async function forget(ids: number[]) {
    if (ids.length === 0) return;
    const sure = await askConfirm({
      title: "Remove from library",
      message:
        "Remove " +
        chosenTitles(ids) +
        " from the library? " +
        (ids.length === 1 ? "The file stays" : "The files stay") +
        " on disk.",
      confirmLabel: "Remove " + countText(ids.length),
      danger: true,
    });
    if (!sure) return;
    await guard(async () => {
      const result = await DeleteSongs(ids, false);
      if (ids.length > 1) setInfo("Removed " + countText(result.removed) + " from the library.");
    });
  }

  async function makeList(): Promise<number> {
    const name = await askText({
      title: "New playlist",
      label: "Playlist name",
      confirmLabel: "Create playlist",
      placeholder: "Warm up",
      maxLength: 60,
      check: (wanted) =>
        takenName(
          wanted,
          playlists().map((x) => x.name),
          "playlist",
        ),
    });
    if (!name) return 0;
    let made = 0;
    await guard(async () => {
      made = (await CreatePlaylist(name)).id;
    });
    return made;
  }

  async function createList() {
    const id = await makeList();
    if (id) setPlaylistId(id);
  }

  async function renameList() {
    const id = playlistId();
    const current = playlists().find((x) => x.id === id);
    if (!current) return;
    const name = await askText({
      title: "Rename playlist",
      label: "Playlist name",
      confirmLabel: "Rename",
      value: current.name,
      maxLength: 60,
      check: (wanted) =>
        takenName(
          wanted,
          playlists()
            .filter((x) => x.id !== id)
            .map((x) => x.name),
          "playlist",
        ),
    });
    if (!name || name === current.name) return;
    await guard(() => RenamePlaylist(id, name));
  }

  async function deleteList() {
    const id = playlistId();
    const current = playlists().find((x) => x.id === id);
    if (!current) return;
    const sure = await askConfirm({
      title: "Delete playlist",
      message: "Delete the playlist " + current.name + "? The songs stay in your library.",
      confirmLabel: "Delete playlist",
      danger: true,
    });
    if (!sure) return;
    await guard(async () => {
      await DeletePlaylist(id);
      setPlaylistId(0);
    });
  }

  function listName(id: number): string {
    return playlists().find((x) => x.id === id)?.name || "the playlist";
  }

  async function addToList(id: number, ids: number[], name = listName(id)) {
    if (!id || ids.length === 0) return;
    await guard(async () => {
      await AddToPlaylist(id, ids);
      setInfo("Added " + countText(ids.length) + " to " + name + ".");
    });
  }

  async function addToNewList(ids: number[]) {
    const id = await makeList();
    if (id) await addToList(id, ids, "the new playlist");
  }

  async function moveToList(id: number, ids: number[], name = listName(id)) {
    const from = playlistId();
    if (!id || !from || ids.length === 0) return;
    await guard(async () => {
      await MoveSongsToPlaylist(from, id, ids);
      setInfo("Moved " + countText(ids.length) + " to " + name + ".");
    });
  }

  async function moveToNewList(ids: number[]) {
    const id = await makeList();
    if (id) await moveToList(id, ids, "the new playlist");
  }

  async function removeFromList(ids: number[]) {
    const id = playlistId();
    if (!id || ids.length === 0) return;
    const sure = await askConfirm({
      title: "Remove from playlist",
      message:
        "Remove " +
        chosenTitles(ids) +
        " from this playlist? " +
        (ids.length === 1 ? "It stays" : "They stay") +
        " in your library.",
      confirmLabel: "Remove " + countText(ids.length),
      danger: true,
    });
    if (!sure) return;
    await guard(() => RemoveSongsFromPlaylist(id, ids));
  }

  async function move(delta: number) {
    const song = selectedSong();
    if (!song || !playlistId() || picked().ids.length > 1) return;
    const index = songs().findIndex((s) => s.id === song.id);
    await guard(() => MoveInPlaylist(playlistId(), song.id, index + delta));
  }

  return (
    <section class="panel ws-panel library-panel" data-panel="library" aria-label="Library">
      <header class="panel-head" data-drag="true">
        <h2 class="panel-title">
          <Icon name="lucide:library-big" />
          Library
          <span class="panel-count">{String(songs().length)}</span>
        </h2>
        <div class="panel-tools">
          <button
            class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
            type="button"
            aria-label="Rescan the library folder"
            data-tip="Rescan the library folder"
            data-command="library.rescan"
            onClick={rescan}
          >
            <Icon name="lucide:refresh-cw" />
          </button>
          <button
            class="krate-button krate-button-primary krate-button-sm"
            type="button"
            aria-label="Import songs"
            data-tip={playlistId() ? "Import songs into the open playlist" : "Import songs from files"}
            data-command="library.import"
            disabled={importing().running}
            onClick={chooseFiles}
          >
            <Icon name="lucide:file-plus" />
            Import
          </button>
          <FoldButton />
        </div>
      </header>

      <div class="pack-status" data-hidden={packLine() ? "false" : "true"} data-tone={packTone()} role="status">
        <LiveText class="pack-status-text" text={packLine()} />
        <button
          class="krate-button krate-button-secondary krate-button-sm"
          type="button"
          onClick={() => void guard(() => (packBusy() ? CancelSongPack() : DismissSongPack()))}
        >
          {packBusy() ? "Cancel" : "Close"}
        </button>
      </div>

      <div class="panel-notices" showIf={!!error() || !!info() || importing().running || importing().errors.length > 0}>
        <div showIf={!!error()}>
          <Notice tone="bad" text={error()} />
        </div>
        <div showIf={!!info() && !error()}>
          <Notice tone="ok" text={info()} />
        </div>
        <div showIf={importing().running}>
          <Notice
            tone="info"
            title="Importing"
            text={importing().done + " of " + importing().total + ": " + importing().current}
          />
        </div>
        <div showIf={!importing().running && importing().errors.length > 0}>
          <Notice tone="warn" title="Some files were not imported" text={importing().errors.join("; ")} />
        </div>
      </div>

      <div class="lib-toolbar">
        <div class="search-box">
          <Icon name="lucide:search" />
          <input
            class="krate-input"
            type="search"
            placeholder="Search songs, artists, tags"
            aria-label="Search the library"
            value={text()}
            onInput={(e: Event) => setText((e.target as HTMLInputElement).value)}
            onKeyDown={(e: KeyboardEvent) => {
              if (e.key === "ArrowDown") {
                e.preventDefault();
                e.stopPropagation();
                focusSongs();
              } else if (e.key === "Escape") {
                setText("");
                (e.target as HTMLInputElement).blur();
              }
            }}
          />
        </div>
        <div class="narrow-only">
          <Select
            id="lib-playlist"
            label="Playlist"
            value={String(playlistId())}
            options={[{ value: "0", label: "All songs" }].concat(
              playlists().map((p) => ({ value: String(p.id), label: p.name })),
            )}
            onChange={(v) => setPlaylistId(Number(v))}
          />
          <button
            class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
            type="button"
            aria-label="New playlist"
            data-tip="New playlist"
            data-command="library.list-new"
            onClick={createList}
          >
            <Icon name="lucide:list-plus" />
          </button>
          <button
            class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
            type="button"
            aria-label="Rename playlist"
            data-tip="Rename the open playlist"
            data-command="library.list-rename"
            disabled={!playlistId()}
            onClick={renameList}
          >
            <Icon name="lucide:pencil" />
          </button>
          <button
            class="krate-button krate-button-destructive krate-button-icon krate-button-sm"
            type="button"
            aria-label="Delete playlist"
            data-tip="Delete the open playlist"
            data-command="library.list-delete"
            disabled={!playlistId()}
            onClick={deleteList}
          >
            <Icon name="lucide:trash-2" />
          </button>
        </div>
      </div>

      <div class="lib">
        <aside class="lib-rail" aria-label="Playlists and tags">
          <div class="rail-head">
            <span class="rail-title">Playlists</span>
            <button
              class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
              type="button"
              aria-label="New playlist"
              data-tip="New playlist"
              data-command="library.list-new"
              onClick={createList}
            >
              <Icon name="lucide:plus" />
            </button>
            <button
              class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
              type="button"
              aria-label="Rename playlist"
              data-tip="Rename the open playlist"
              data-command="library.list-rename"
              disabled={!playlistId()}
              onClick={renameList}
            >
              <Icon name="lucide:pencil" />
            </button>
            <button
              class="krate-button krate-button-destructive krate-button-icon krate-button-sm"
              type="button"
              aria-label="Delete playlist"
              data-tip="Delete the open playlist"
              data-command="library.list-delete"
              disabled={!playlistId()}
              onClick={deleteList}
            >
              <Icon name="lucide:trash-2" />
            </button>
          </div>
          <button
            class="rail-item"
            type="button"
            data-active={playlistId() === 0 ? "true" : "false"}
            onClick={() => setPlaylistId(0)}
          >
            <span class="rail-label">
              <Icon name="lucide:music" />
              All songs
            </span>
          </button>
          {playlists().map((p) => (
            <button
              class="rail-item"
              type="button"
              key={p.id}
              data-active={playlistId() === p.id ? "true" : "false"}
              onClick={() => setPlaylistId(p.id)}
            >
              <span class="rail-label">
                <Icon name="lucide:list-music" />
                {p.name}
              </span>
              <span class="rail-count">{p.count}</span>
            </button>
          ))}
          <span class="rail-title" showIf={tags().length > 0}>
            Tags
          </span>
          {tags().map((t) => (
            <button
              class="rail-item"
              type="button"
              key={t.name}
              data-active={tag() === t.name ? "true" : "false"}
              onClick={() => setTag(tag() === t.name ? "" : t.name)}
            >
              <span class="rail-label">
                <Icon name="lucide:tag" />
                {t.name}
              </span>
              <span class="rail-count">{t.count}</span>
            </button>
          ))}
        </aside>

        <div class="lib-songs">
          <div class="song-head" role="row">
            <button
              class="col-head num-head"
              type="button"
              data-sorted={sort() === "added" ? "true" : "false"}
              data-tip="Newest first"
              onClick={() => setSort("added")}
            >
              #
            </button>
            <button
              class="col-head"
              type="button"
              data-sorted={sort() === "title" ? "true" : "false"}
              onClick={() => setSort("title")}
            >
              Title
              <Icon name="lucide:arrow-down" />
            </button>
            <button
              class="col-head col-artist"
              type="button"
              data-sorted={sort() === "artist" ? "true" : "false"}
              onClick={() => setSort("artist")}
            >
              Artist
              <Icon name="lucide:arrow-down" />
            </button>
            <span class="col-head col-album">Album</span>
            <button
              class="col-head num"
              type="button"
              data-sorted={sort() === "duration" ? "true" : "false"}
              data-tip="Longest first"
              onClick={() => setSort("duration")}
            >
              Time
              <Icon name="lucide:arrow-down" />
            </button>
            <span />
          </div>

          <div class="loading-state" data-on={!ready() ? "true" : "false"}>
            <Icon name="lucide:loader" />
            Loading the library
          </div>
          <div class="empty-state" showIf={ready() && songs().length === 0 && !text() && !tag() && !playlistId()}>
            <span class="empty-icon">
              <Icon name="lucide:list-music" />
            </span>
            <span class="empty-title">Your library is empty</span>
            <span>Import audio files or download a song to start practising.</span>
            <button
              class="krate-button krate-button-secondary krate-button-sm"
              type="button"
              disabled={importing().running}
              onClick={chooseFiles}
            >
              <Icon name="lucide:file-plus" />
              Import songs
            </button>
          </div>
          <div class="empty-state" showIf={ready() && songs().length === 0 && (!!text() || !!tag())}>
            <span class="empty-icon">
              <Icon name="lucide:search-x" />
            </span>
            <span class="empty-title">Nothing matches</span>
            <span>Clear the search, tag or playlist to see more songs.</span>
          </div>
          <div class="empty-state" showIf={ready() && songs().length === 0 && !text() && !tag() && !!playlistId()}>
            <span class="empty-icon">
              <Icon name="lucide:list-plus" />
            </span>
            <span class="empty-title">This playlist is empty</span>
            <span>Import songs straight into it, or right-click a song in All songs to add it.</span>
            <button
              class="krate-button krate-button-secondary krate-button-sm"
              type="button"
              disabled={importing().running}
              onClick={chooseFiles}
            >
              <Icon name="lucide:file-plus" />
              Import to playlist
            </button>
          </div>

          <div class="song-list" tabindex={0} aria-label="Songs" aria-multiselectable="true" onKeyDown={onListKey}>
            {songs().map((s, i) => (
              <div
                class="song-row"
                key={s.id}
                data-song={String(s.id)}
                data-selected={picked().ids.includes(s.id) ? "true" : "false"}
                data-loaded={loadedId() === s.id ? "true" : "false"}
                data-loading={loadingId() === s.id ? "true" : "false"}
                onClick={(e: MouseEvent) =>
                  setPicked(pickClick(picked(), shownOrder(), s.id, e.ctrlKey || e.metaKey, e.shiftKey))
                }
                onDoubleClick={() => loadSong(s.id)}
                onContextMenu={(e: MouseEvent) => openMenu(e, s.id)}
              >
                <span class="song-state">
                  <span class="song-index mono">{String(i + 1)}</span>
                  <Icon name="lucide:audio-lines" />
                </span>
                <span class="song-cell song-title-cell">
                  <span class="thumb">
                    {artwork() && thumbs()[s.id] ? <img alt="" src={thumbs()[s.id]} /> : <Icon name="lucide:music" />}
                  </span>
                  <span class="song-title">{s.title}</span>
                </span>
                <span class="song-cell song-artist">{s.artist || "Unknown artist"}</span>
                <span class="song-cell song-album">{s.album || ""}</span>
                <span class="song-meta">{formatDurationMs(s.durationMs)}</span>
                <span class="song-actions">
                  <button
                    class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
                    type="button"
                    aria-label={"Edit " + s.title}
                    data-tip="Edit details"
                    onClick={() => edit(s.id)}
                  >
                    <Icon name="lucide:pencil" />
                  </button>
                  <button
                    class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
                    type="button"
                    aria-label={"More actions for " + s.title}
                    data-tip="Add to a playlist, remove or delete"
                    onClick={(e: MouseEvent) => openMenu(e, s.id)}
                  >
                    <Icon name="lucide:ellipsis" />
                  </button>
                  <button
                    class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
                    type="button"
                    aria-label={"Load " + s.title}
                    data-tip="Load into the player"
                    data-keys="Enter"
                    onClick={() => loadSong(s.id)}
                  >
                    <Icon name="lucide:arrow-right-to-line" />
                  </button>
                </span>
              </div>
            ))}
          </div>
        </div>
      </div>

      <div class="bulk-bar" role="toolbar" aria-label="Selected songs" showIf={picked().ids.length > 1}>
        <LiveText class="bulk-count" text={picked().ids.length + " songs selected"} />
        <button
          class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
          type="button"
          aria-label="Clear the selection"
          data-tip="Clear the selection"
          onClick={() => setPicked(nothingPicked())}
        >
          <Icon name="lucide:x" />
        </button>
        <div class="bulk-actions">
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            aria-haspopup="menu"
            onClick={(e: MouseEvent) => openBulkMenu(e, addItems)}
          >
            <Icon name="lucide:list-plus" />
            Add to
          </button>
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            aria-haspopup="menu"
            showIf={!!playlistId()}
            onClick={(e: MouseEvent) => openBulkMenu(e, moveItems)}
          >
            <Icon name="lucide:list-end" />
            Move to
          </button>
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            data-tip="Edit artist, album and tags together"
            onClick={() => void editMany(chosenIds())}
          >
            <Icon name="lucide:pencil" />
            Edit
          </button>
          <button
            class="krate-button krate-button-destructive krate-button-sm"
            type="button"
            aria-haspopup="menu"
            onClick={(e: MouseEvent) => openBulkMenu(e, removeItems)}
          >
            <Icon name="lucide:trash-2" />
            Remove
          </button>
        </div>
      </div>

      <Menu
        id="song-menu"
        open={menuOpen()}
        x={menuX()}
        y={menuY()}
        items={menuList()}
        onClose={() => setMenuOpen(false)}
      />
    </section>
  );
}
