/** Videos are sent as-is (browsers can't re-encode them cheaply), so the size cap is enforced here first. */
export const MAX_VIDEO_BYTES = 30 * 1024 * 1024;
export const MAX_PHOTO_BYTES = 15 * 1024 * 1024;

const VIDEO_EXTENSIONS = /\.(mp4|m4v|mov|webm)$/i;

export function isVideoFile(file: File): boolean {
  return file.type.startsWith('video/') || VIDEO_EXTENSIONS.test(file.name);
}

export interface PreparedVideo {
  file: File;
  previewUrl: string;
  /** JPEG still frame, or null when the browser could not decode the video (e.g. an unsupported codec). */
  poster: Blob | null;
  /** Seconds; 0 when unknown. */
  duration: number;
  width: number;
  height: number;
  bytes: number;
}

export class VideoTooLargeError extends Error {
  constructor(public bytes: number) {
    super('Videos can be up to 30 MB. Trim it or record a shorter clip.');
    this.name = 'VideoTooLargeError';
  }
}

/**
 * Checks the size and grabs a poster frame for the wall. The video itself is never re-encoded.
 * Poster extraction is best-effort: a phone that can't decode its own clip still gets to send it.
 */
export async function prepareVideoFile(file: File): Promise<PreparedVideo> {
  if (file.size > MAX_VIDEO_BYTES) throw new VideoTooLargeError(file.size);

  const previewUrl = URL.createObjectURL(file);
  const base: PreparedVideo = { file, previewUrl, poster: null, duration: 0, width: 0, height: 0, bytes: file.size };

  try {
    const frame = await grabFrame(previewUrl);
    return { ...base, ...frame };
  } catch {
    return base;
  }
}

function grabFrame(url: string): Promise<Pick<PreparedVideo, 'poster' | 'duration' | 'width' | 'height'>> {
  return new Promise((resolve, reject) => {
    const video = document.createElement('video');
    video.muted = true;
    video.playsInline = true;
    video.preload = 'auto';

    let settled = false;
    const timeout = setTimeout(() => fail(new Error('timed out reading the video')), 8000);
    const cleanup = () => {
      clearTimeout(timeout);
      video.removeAttribute('src');
      video.load();
    };
    const fail = (err: Error) => {
      settled = true;
      cleanup();
      reject(err);
    };

    video.onerror = () => fail(new Error('could not decode the video'));
    video.onloadedmetadata = () => {
      // A frame a little way in avoids the black first frame many phones record.
      const d = Number.isFinite(video.duration) ? video.duration : 0;
      const seekTo = d > 1 ? Math.min(0.5, d / 4) : 0.01;
      // iOS Safari only decodes frames after play() has been called, even on a detached element.
      Promise.resolve(video.play())
        .catch(() => {})
        .finally(() => {
          video.pause();
          video.currentTime = seekTo;
        });
    };
    video.onseeked = () => {
      if (settled) return;
      settled = true;
      const w = video.videoWidth;
      const h = video.videoHeight;
      if (!w || !h) return fail(new Error('video has no picture'));
      const scale = Math.min(1, 960 / Math.max(w, h));
      const canvas = document.createElement('canvas');
      canvas.width = Math.round(w * scale);
      canvas.height = Math.round(h * scale);
      const ctx = canvas.getContext('2d');
      if (!ctx) return fail(new Error('no canvas'));
      ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
      canvas.toBlob(
        (blob) => {
          const duration = Number.isFinite(video.duration) ? video.duration : 0;
          cleanup();
          resolve({ poster: blob, duration, width: w, height: h });
        },
        'image/jpeg',
        0.82,
      );
    };
    video.src = url;
  });
}

export function formatDuration(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return '';
  const s = Math.round(seconds);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}
