'use strict';
'require view';
'require form';
'require fs';
'require uci';
'require ui';

var helperPath = '/usr/libexec/zapretify-luci';
var servicePath = '/etc/init.d/zapretify';

function notifyError(message) {
	ui.addNotification(null, E('p', message), 'error');
}

function runService(action) {
	return fs.exec(servicePath, [action]).then(function(result) {
		if (result.code !== 0) {
			notifyError(_('Ошибка службы: ') + (result.stderr || _('неизвестная ошибка')));
			return;
		}
		location.reload();
	}).catch(function(error) {
		notifyError(_('Ошибка службы: ') + error);
	});
}

function statusBadge(ok, okText, failedText) {
	return E('span', {
		'style': 'display:inline-block;padding:2px 8px;border-radius:3px;color:#fff;background:' + (ok ? '#2e7d32' : '#c62828')
	}, ok ? okText : failedText);
}

function renderStatus(status) {
	var rows = [
		[_('Демон'), statusBadge(status.daemon === 1, _('работает'), _('остановлен'))],
		[_('DPI-обход (nfqws)'), statusBadge(status.nfqws === 1, _('работает'), _('остановлен'))],
		[_('Автозапуск'), statusBadge(status.autostart === 1, _('включён'), _('выключен'))],
		[_('IPSet'), E('strong', {}, status.ipset_mode || _('неизвестно'))]
	];
	return E('div', { 'class': 'cbi-section' }, [
		E('h3', _('Состояние')),
		E('table', { 'class': 'table' }, rows.map(function(row) {
			return E('tr', [E('td', { 'style': 'width:220px' }, row[0]), E('td', [row[1]])]);
		})),
		E('div', { 'style': 'display:flex;gap:8px;flex-wrap:wrap;margin-top:12px' }, [
			E('button', { 'class': 'cbi-button cbi-button-apply', 'click': function() { runService('start'); } }, _('Запустить')),
			E('button', { 'class': 'cbi-button cbi-button-reset', 'click': function() { runService('stop'); } }, _('Остановить')),
			E('button', { 'class': 'cbi-button cbi-button-action', 'click': function() { runService('restart'); } }, _('Перезапустить')),
			E('button', { 'class': 'cbi-button cbi-button-action', 'click': function() { location.reload(); } }, _('Обновить'))
		])
	]);
}

function copyText(text) {
	if (navigator.clipboard && window.isSecureContext) {
		return navigator.clipboard.writeText(text);
	}
	return new Promise(function(resolve, reject) {
		var area = E('textarea', { 'style': 'position:fixed;left:-9999px;top:0' });
		area.value = text;
		document.body.appendChild(area);
		area.focus();
		area.select();
		var copied = document.execCommand('copy');
		area.remove();
		if (copied) {
			resolve();
		} else {
			reject(new Error(_('браузер запретил копирование')));
		}
	});
}

function renderTelegram(initialLink) {
	var linkInput = E('input', {
		'type': 'text',
		'class': 'cbi-input-text',
		'readonly': 'readonly',
		'style': 'width:100%;margin:8px 0',
		'click': function() { this.select(); }
	});
	var openLink = E('a', { 'class': 'cbi-button cbi-button-apply', 'target': '_blank', 'rel': 'noopener' }, _('Открыть в Telegram'));
	var refreshButton = E('button', { 'class': 'cbi-button cbi-button-action' }, _('Сформировать ссылку'));
	var generateButton = E('button', { 'class': 'cbi-button cbi-button-action' }, _('Сгенерировать новый секрет'));

	function setLink(link) {
		linkInput.value = link || '';
		openLink.href = link || '#';
	}

	function refreshLink() {
		refreshButton.disabled = true;
		return fs.exec(helperPath, ['telegram-link']).then(function(result) {
			refreshButton.disabled = false;
			if (result.code !== 0) {
				notifyError(_('Не удалось сформировать ссылку: ') + (result.stderr || _('проверьте настройки')));
				return false;
			}
			setLink((result.stdout || '').trim());
			return true;
		}).catch(function(error) {
			refreshButton.disabled = false;
			notifyError(_('Не удалось сформировать ссылку: ') + error);
			return false;
		});
	}

	openLink.addEventListener('click', function(event) {
		if (!linkInput.value) {
			event.preventDefault();
		}
	});
	refreshButton.addEventListener('click', refreshLink);
	generateButton.addEventListener('click', function() {
		if (!window.confirm(_('Сменить секрет? Подключённые клиенты должны будут обновить прокси-ссылку.'))) {
			return;
		}
		generateButton.disabled = true;
		fs.exec(helperPath, ['generate-secret']).then(function(result) {
			if (result.code !== 0) {
				notifyError(_('Не удалось сменить секрет: ') + (result.stderr || _('неизвестная ошибка')));
				return false;
			}
			var secretInput = document.querySelector('#view input[type="password"]');
			if (secretInput) {
				secretInput.value = (result.stdout || '').trim();
			}
			return refreshLink().then(function() {
				ui.addNotification(null, E('p', _('Новый секрет сохранён. Обновите прокси в клиентах Telegram.')), 'info');
				return true;
			});
		}).catch(function(error) {
			notifyError(_('Не удалось сменить секрет: ') + error);
		}).finally(function() {
			generateButton.disabled = false;
		});
	});

	setLink(initialLink);
	return E('div', { 'class': 'cbi-section' }, [
		E('h3', _('Подключение Telegram')),
		E('p', _('Ссылка содержит секрет. Отправляйте её только доверенным устройствам.')),
		linkInput,
		E('div', { 'style': 'display:flex;gap:8px;flex-wrap:wrap' }, [
			openLink,
			E('button', {
				'class': 'cbi-button cbi-button-action',
				'click': function() {
					copyText(linkInput.value).then(function() {
						ui.addNotification(null, E('p', _('Ссылка скопирована')), 'info');
					}).catch(function(error) {
						notifyError(_('Не удалось скопировать ссылку: ') + error.message);
					});
				}
			}, _('Копировать')),
			refreshButton,
			generateButton
		])
	]);
}

function renderIPSet(status) {
	var select = E('select', { 'class': 'cbi-input-select' }, [
		E('option', { 'value': 'none' }, _('Выключен')),
		E('option', { 'value': 'loaded' }, _('Загруженная база')),
		E('option', { 'value': 'any' }, _('Все IP'))
	]);
	select.value = status.ipset_mode || 'none';
	var button = E('button', {
		'class': 'cbi-button cbi-button-apply',
		'style': 'margin-left:8px',
		'click': function() {
			button.disabled = true;
			fs.exec(helperPath, ['set-ipset-mode', select.value]).then(function(result) {
				if (result.code !== 0) {
					button.disabled = false;
					notifyError(_('Не удалось изменить IPSet: ') + (result.stderr || _('неизвестная ошибка')));
					return;
				}
				return fs.exec(servicePath, ['restart']).then(function(restartResult) {
					if (restartResult.code !== 0) {
						button.disabled = false;
						notifyError(_('Режим сохранён, но служба не перезапустилась'));
						return;
					}
					location.reload();
				});
			});
		}
	}, _('Применить'));
	return E('div', { 'class': 'cbi-section' }, [
		E('h3', _('Режим IPSet')),
		E('p', _('Изменение применяется с перезапуском службы.')),
		E('div', [select, button])
	]);
}

function renderAutostart(status) {
	var button = E('button', {
		'class': 'cbi-button cbi-button-action',
		'click': function() {
			button.disabled = true;
			fs.exec(helperPath, ['set-autostart', status.autostart === 1 ? '0' : '1']).then(function(result) {
				if (result.code !== 0) {
					button.disabled = false;
					notifyError(_('Не удалось изменить автозапуск'));
					return;
				}
				location.reload();
			});
		}
	}, status.autostart === 1 ? _('Выключить автозапуск') : _('Включить автозапуск'));
	return E('div', { 'class': 'cbi-section' }, [
		E('h3', _('Автозапуск')),
		E('p', _('Запуск Zapretify вместе с OpenWrt.')), button
	]);
}

return view.extend({
	load: function() {
		return Promise.all([
			L.resolveDefault(fs.exec(helperPath, ['status']), { code: 1, stdout: '{}' }),
			L.resolveDefault(fs.read('/tmp/zapretify-strategies/strategies.json'), null),
			L.resolveDefault(fs.read('/usr/share/zapretify/strategies.json'), null),
			uci.load('zapretify'),
			L.resolveDefault(fs.exec(helperPath, ['telegram-link']), { code: 1, stdout: '' })
		]);
	},

	render: function(data) {
		var status = { daemon: 0, nfqws: 0, autostart: 0, ipset_mode: 'none', version: '0.1.2' };
		try {
			status = Object.assign(status, JSON.parse(data[0].stdout || '{}'));
		} catch (e) {
			notifyError(_('Не удалось прочитать состояние Zapretify'));
		}

		var strategies = [{ id: 'working', name: _('Telegram (проверенная)') }];
		var catalogText = data[1] || data[2];
		if (catalogText) {
			try {
				var catalog = JSON.parse(catalogText);
				if (Array.isArray(catalog.strategies)) {
					strategies = strategies.concat(catalog.strategies);
				}
			} catch (e) {
				notifyError(_('Не удалось прочитать каталог стратегий'));
			}
		}

		var page = E('div', [
			E('h2', _('Zapretify for OpenWrt')),
			E('p', _('Telegram-прокси для локальной сети и десинхронизация DPI. Версия ') + status.version),
			E('p', [E('a', { 'href': L.url('admin/services/zapretify/strategies') }, _('Открыть подбор стратегии →'))]),
			renderStatus(status),
			renderTelegram(data[4].code === 0 ? (data[4].stdout || '').trim() : ''),
			renderIPSet(status),
			renderAutostart(status)
		]);

		var map = new form.Map('zapretify', _('Параметры'), _('Настройки применяются с перезапуском службы.'));
		var section = map.section(form.TypedSection, 'zapretify', _('Основные настройки'));
		section.anonymous = true;
		section.addremove = false;
		section.cfgsections = function() { return ['main']; };
		var option = section.option(form.Value, 'listen_addr', _('LAN-адрес'));
		option.datatype = 'ip4addr';
		option.rmempty = false;
		option = section.option(form.Value, 'port', _('Порт Telegram'));
		option.datatype = 'port';
		option.rmempty = false;
		option = section.option(form.Value, 'secret', _('Секрет Telegram'));
		option.password = true;
		option.rmempty = false;
		option.validate = function(sectionId, value) {
			var normalized = value.replace(/^(dd|ee)/i, '');
			return /^[0-9a-fA-F]{32}$/.test(normalized) ? true : _('Нужны 32 hex-символа, допускается префикс dd или ee');
		};
		option = section.option(form.Value, 'cf_ipv4', _('Cloudflare IPv4'), _('Оставьте пустым для обычного DNS.'));
		option.datatype = 'ip4addr';
		option.rmempty = true;
		option = section.option(form.Flag, 'dpi', _('Включить DPI-обход'));
		option.default = '1';
		option.rmempty = false;
		option = section.option(form.ListValue, 'strategy', _('Стратегия DPI'));
		strategies.forEach(function(strategy) { option.value(strategy.id, strategy.name); });
		option.default = 'working';
		option.rmempty = false;
		option = section.option(form.Value, 'dpi_queue', _('NFQUEUE'));
		option.datatype = 'uinteger';
		option.rmempty = false;
		option = section.option(form.Value, 'lists_dir', _('Каталог списков'));
		option.datatype = 'directory';
		option.rmempty = false;
		option = section.option(form.Value, 'strategies_dir', _('Каталог обновлённых стратегий'));
		option.datatype = 'directory';
		option.rmempty = false;
		option = section.option(form.Value, 'log', _('Файл журнала'));
		option.rmempty = false;

		return map.render().then(function(formNode) {
			page.appendChild(formNode);
			return page;
		});
	},

	handleSaveApply: null,
	handleSave: null,
	handleReset: null
});
