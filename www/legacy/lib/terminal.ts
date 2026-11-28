import type { ClientType } from './pb/common';

export interface TerminalConnectionIdentity {
	clientID: string | undefined;
	clientType: ClientType | undefined;
	platform: string | undefined;
	windowsMode: boolean;
}

export const terminalConnectionIdentity = (
	clientID: string | undefined,
	clientType: ClientType | undefined,
	platform: string | undefined,
): TerminalConnectionIdentity => ({
	clientID,
	clientType,
	platform,
	windowsMode: platform?.includes("windows") ?? false,
});

interface CloseableTerminalSocket {
	close(code?: number): void;
}

export interface TerminalConnectionLifecycle<T extends CloseableTerminalSocket> {
	connect(
		clientID: string,
		clientType: ClientType,
		height: number,
		width: number,
	): Promise<T | undefined>;
	isCurrent(socket: T): boolean;
	close(): void;
}

export const terminalWebsocketUrl = async (
	clientID: string,
	clientType: ClientType,
	height: number,
	width: number,
): Promise<string> => {
	const query = new URLSearchParams();
	query.set("client_type", clientType.toString());
	query.set("height", height.toString());
	query.set("width", width.toString());

	const url = new URL(`${location.protocol}//${location.host}`);
	url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
	if (!url.pathname.endsWith("/")) {
		`${url.pathname}/`;
	}
	url.pathname += `api/v1/pty/${clientID}`;
	url.search = `?${query.toString()}`;

	url.search = `?${query.toString()}`;
	return url.toString();
};

export const createTerminalConnectionLifecycle = <T extends CloseableTerminalSocket>(
	openSocket: (url: string) => T,
): TerminalConnectionLifecycle<T> => {
	let generation = 0;
	let socket: T | undefined;

	const closeSocket = () => {
		const socketToClose = socket;
		socket = undefined;
		socketToClose?.close(1000);
	};

	return {
		async connect(clientID, clientType, height, width) {
			const connectGeneration = ++generation;
			closeSocket();
			const url = await terminalWebsocketUrl(clientID, clientType, height, width);
			if (connectGeneration !== generation) {
				return undefined;
			}

			const nextSocket = openSocket(url);
			if (connectGeneration !== generation) {
				nextSocket.close(1000);
				return undefined;
			}
			socket = nextSocket;
			return nextSocket;
		},
		isCurrent(expectedSocket) {
			return socket === expectedSocket;
		},
		close() {
			generation++;
			closeSocket();
		},
	};
};
