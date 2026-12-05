import { useState } from 'preact/hooks';
import { PageHead } from '../components/Common';
import { clearFavorites, clearHistory, getSettings, saveSettings } from '../store';

export function Settings() {
  const current = getSettings();
  const [autoSkip, setAutoSkip] = useState(current.autoSkip);
  const [quality, setQuality] = useState(current.quality);
  const [message, setMessage] = useState('');

  return (
    <div class="page settings">
      <PageHead kana="設定" title="Настройки" />

      <section class="panel">
        <h2>Плеер</h2>
        <label class="check">
          <input
            type="checkbox"
            checked={autoSkip}
            onChange={(event) => {
              const value = (event.target as HTMLInputElement).checked;
              setAutoSkip(value);
              saveSettings({ autoSkip: value });
            }}
          />
          <span>Автоматически пропускать опенинг и эндинг</span>
        </label>
        <div class="panel-row">
          <span class="label">Качество по умолчанию</span>
          <select
            class="field"
            value={quality}
            onChange={(event) => {
              const value = (event.target as HTMLSelectElement).value;
              setQuality(value);
              saveSettings({ quality: value });
            }}
          >
            <option value="480">480p</option>
            <option value="720">720p</option>
            <option value="1080">1080p</option>
          </select>
        </div>
      </section>

      <section class="panel">
        <h2>Данные</h2>
        <p class="panel-text">Избранное и история хранятся только на этом компьютере.</p>
        {message && <p role="status">{message}</p>}
        <div class="panel-row">
          <button
            type="button"
            class="btn"
            onClick={() => {
              clearHistory();
              setMessage('История очищена.');
            }}
          >
            Очистить историю
          </button>
          <button
            type="button"
            class="btn"
            onClick={() => {
              clearFavorites();
              setMessage('Избранное очищено.');
            }}
          >
            Очистить избранное
          </button>
        </div>
      </section>
    </div>
  );
}
