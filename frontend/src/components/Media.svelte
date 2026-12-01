<script lang="ts">
  import { isVideo, type Photo } from '../lib/api';

  /**
   * Renders a photo or a video inside a square-ish box the parent sizes.
   * - still:    an image; videos show their poster (or first frame) with a play badge
   * - play:     videos autoplay inline (muted unless `muted` is false); used by the wall spotlight
   * - controls: videos get native controls; used by the phone lightbox and the host panel
   */
  interface Props {
    photo: Photo;
    mode?: 'still' | 'play' | 'controls';
    muted?: boolean;
    loop?: boolean;
    eager?: boolean;
    alt?: string;
    class?: string;
    /** Seconds, once the video's metadata has loaded. */
    onduration?: (seconds: number) => void;
    onended?: () => void;
    /** The browser could not play this video (unsupported codec, network error). */
    onfailed?: () => void;
  }

  let {
    photo,
    mode = 'still',
    muted = true,
    loop = false,
    eager = false,
    alt,
    class: className = '',
    onduration,
    onended,
    onfailed,
  }: Props = $props();

  let video = $derived(isVideo(photo));
  let label = $derived(
    alt ??
      (photo.caption
        ? `${photo.caption}, shared by ${photo.nickname}`
        : `${video ? 'Video' : 'Photo'} shared by ${photo.nickname}`),
  );

  let videoEl = $state<HTMLVideoElement | null>(null);

  // Keep the element's muted property in sync, and fall back to muted playback when the browser
  // refuses sound without a user gesture (autoplay policy).
  $effect(() => {
    const el = videoEl;
    if (!el || mode !== 'play') return;
    el.muted = muted;
    const attempt = el.play();
    if (attempt) {
      attempt.catch(() => {
        if (!el.muted) {
          el.muted = true;
          el.play().catch(() => {});
        }
      });
    }
  });

  function handleMetadata() {
    const d = videoEl?.duration ?? 0;
    if (Number.isFinite(d) && d > 0) onduration?.(d);
  }
</script>

<div class="media {className}">
  {#if !video}
    <img
      src={photo.imageUrl}
      alt={label}
      width="600"
      height="600"
      loading={eager ? 'eager' : 'lazy'}
      decoding="async"
    />
  {:else if mode === 'still'}
    {#if photo.posterUrl}
      <img src={photo.posterUrl} alt={label} width="600" height="600" loading={eager ? 'eager' : 'lazy'} decoding="async" />
    {:else}
      <!-- No poster: let the browser show the first frame. #t skips the black frame some phones record. -->
      <video src="{photo.imageUrl}#t=0.1" preload="metadata" muted playsinline aria-label={label}></video>
    {/if}
    <span class="badge" aria-hidden="true">
      <svg viewBox="0 0 24 24"><path d="M8 5.5v13l10.5-6.5z" fill="currentColor" /></svg>
    </span>
  {:else if mode === 'play'}
    <video
      bind:this={videoEl}
      src={photo.imageUrl}
      poster={photo.posterUrl || undefined}
      autoplay
      muted
      playsinline
      {loop}
      preload="auto"
      aria-label={label}
      onloadedmetadata={handleMetadata}
      onended={() => onended?.()}
      onerror={() => onfailed?.()}
    ></video>
  {:else}
    <!-- Guest clips have no caption tracks; the handwritten caption is shown next to the video. -->
    <!-- svelte-ignore a11y_media_has_caption -->
    <video
      src={photo.imageUrl}
      poster={photo.posterUrl || undefined}
      controls
      playsinline
      preload="metadata"
      aria-label={label}
      onloadedmetadata={handleMetadata}
      onerror={() => onfailed?.()}
    ></video>
  {/if}
</div>

<style>
  .media {
    position: relative;
    width: 100%;
    height: 100%;
    container-type: size;
  }

  img,
  video {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: cover;
    /* Faces in portrait phone shots usually sit in the upper third. */
    object-position: 50% 35%;
    background: #1c1917;
  }

  .badge {
    position: absolute;
    right: 5cqmin;
    bottom: 5cqmin;
    width: 18cqmin;
    height: 18cqmin;
    min-width: 22px;
    min-height: 22px;
    display: grid;
    place-items: center;
    border-radius: 999px;
    background: rgba(12, 10, 9, 0.72);
    color: #fffaf0;
    box-shadow: 0 2px 8px rgba(0, 0, 0, 0.35);
    pointer-events: none;
  }

  .badge svg {
    width: 55%;
    height: 55%;
    margin-left: 8%;
  }
</style>
