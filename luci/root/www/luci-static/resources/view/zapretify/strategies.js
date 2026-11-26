'use strict';
'require view';
'require fs';
'require ui';
'require poll';

var helperPath = '/usr/libexec/zapretify-luci';
var stateContent;
var startButton;
var cancelButton;

function parseState(result) {
	if (result.code !== 0) {
		throw new Error(result.stderr || _('RPC-помощник недоступен'));
	}
	return JSON.parse(result.stdout || '{}');
}

function serviceList(services, success) {
	var names = (services || []).filter(function(service) {
		return service.success === success;
	}).map(function(service) {
		return service.name;
	});
	return names.length ? names.join(', ') : '—';
}

function applyStrategy(result) {
	var button = this;
	button.disabled = true;
	fs.exec(helperPath, ['autoselect-apply', result.id]).then(function(response) {
		button.disabled = false;
		if (response.code !== 0) {
			ui.addNotification(null, E('p', _('Не удалось применить стратегию: ') + (response.stderr || _('ошибка'))), 'error');
			return;
		}
		ui.addNotification(null, E('p', _('Стратегия применена: ') + result.name), 'info');
	}).catch(function(error) {
		button.disabled = false;
		ui.addNotification(null, E('p', _('Не удалось применить стратегию: ') + error), 'error');
	});
}

function renderFinalist(result, index) {
	var latency = Math.round((result.latency || 0) / 1000000);
	return E('div', { 'class': 'cbi-section', 'style': 'margin-top:16px' }, [
		E('h3', (index + 1) + '. ' + result.name),
		E('p', _('Доступно сервисов: ') + result.success_count + '/' + result.total_count + ' · ' + _('Средняя задержка: ') + latency + ' ' + _('мс')),
		E('p', [E('strong', { 'style': 'color:#2e7d32' }, '✓ ' + _('Открывается:')), ' ' + serviceList(result.services, true)]),
		E('p', [E('strong', { 'style': 'color:#c62828' }, '× ' + _('Не открывается:')), ' ' + serviceList(result.services, false)]),
		result.error ? E('p', { 'style': 'color:#c62828' }, result.error) : '',
		E('button', {
			'class': 'cbi-button cbi-button-apply',
			'click': function() { applyStrategy.call(this, result); }
		}, _('Применить эту стратегию'))
	]);
}

function renderState(state) {
	startButton.disabled = state.running === true;
	cancelButton.disabled = state.running !== true;
	var nodes = [];
	if (state.running) {
		nodes.push(E('h3', _('Идёт проверка стратегий')));
		nodes.push(E('p', _('Проверка ') + (state.current || 0) + '/' + (state.total || 0) + ': ' + (state.current_name || _('подготовка'))));
		nodes.push(E('progress', {
			'max': state.total || 1,
			'value': Math.max(0, (state.current || 1) - 1),
			'style': 'width:100%;height:20px'
		}));
		nodes.push(E('p', _('Сервисы проверяются параллельно. Во время подбора соединение может кратковременно прерываться.')));
	} else {
		if (state.summary) {
			nodes.push(E('p', { 'class': 'alert-message' }, state.summary));
		}
		var finalists = state.finalists || [];
		finalists.forEach(function(result, index) {
			nodes.push(renderFinalist(result, index));
		});
		if (!finalists.length && !state.summary) {
			nodes.push(E('p', _('Нажмите «Начать подбор», чтобы проверить все стратегии.')));
		}
	}
	stateContent.replaceChildren.apply(stateContent, nodes);
}

function refreshState() {
	return fs.exec(helperPath, ['autoselect-status']).then(function(result) {
		renderState(parseState(result));
	}).catch(function(error) {
		startButton.disabled = false;
		cancelButton.disabled = true;
		stateContent.replaceChildren(E('p', { 'class': 'alert-message error' }, _('Не удалось получить состояние: ') + error.message));
	});
}

return view.extend({
	load: function() {
		return L.resolveDefault(fs.exec(helperPath, ['autoselect-status']), { code: 1, stdout: '{}' });
	},

	render: function(result) {
		startButton = E('button', {
			'class': 'cbi-button cbi-button-apply',
			'click': function() {
				startButton.disabled = true;
				fs.exec(helperPath, ['autoselect-start']).then(function(response) {
					if (response.code !== 0) {
						startButton.disabled = false;
						ui.addNotification(null, E('p', _('Не удалось запустить подбор: ') + (response.stderr || _('ошибка'))), 'error');
					}
					return refreshState();
				});
			}
		}, _('Начать подбор'));
		cancelButton = E('button', {
			'class': 'cbi-button cbi-button-reset',
			'click': function() {
				if (!window.confirm(_('Отменить подбор и восстановить исходную стратегию?'))) {
					return;
				}
				cancelButton.disabled = true;
				fs.exec(helperPath, ['autoselect-cancel']).then(refreshState);
			}
		}, _('Отменить'));
		stateContent = E('div', { 'style': 'margin-top:16px' });

		try {
			renderState(parseState(result));
		} catch (error) {
			stateContent.textContent = error.message;
		}
		poll.add(refreshState, 2);

		return E('div', [
			E('h2', _('Подбор стратегии DPI')),
			E('p', _('Рейтинг зависит от числа доступных сервисов, затем от средней задержки. После проверки можно выбрать до пяти лучших стратегий.')),
			E('p', [E('a', { 'href': L.url('admin/services/zapretify') }, _('← Вернуться к Zapretify'))]),
			E('div', { 'style': 'display:flex;gap:8px;flex-wrap:wrap' }, [startButton, cancelButton]),
			stateContent
		]);
	},

	handleSaveApply: null,
	handleSave: null,
	handleReset: null
});
