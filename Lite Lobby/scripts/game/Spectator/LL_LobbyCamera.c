// Client-local static camera for the pre-game stages, deleted when GAME starts. Without
// it the view and the audio listener sit at an engine default, under the sea on some
// terrains. It stands outside the world because the server sends a player without a body
// whatever lies within streaming reach of their camera. Input is disabled: a flyable
// camera during slotting is free reconnaissance. Uses the spectator camera prefab (no
// RplComponent).
class LL_LobbyCamera
{
	// The game's own limit for the Game Master camera beyond the world box; from there every
	// point of the world lies beyond the default streaming reach of 1500 m.
	protected static const float OUT_OF_REACH_MARGIN = 2000.0;

	// Clears any terrain and keeps the listener above the sea.
	protected static const float WORLD_HEIGHT = 300.0;

	// Keys that make sense with no character while no menu is open. Defined in
	// Configs/System/chimeraInputCommon.conf.
	protected static const string INPUT_CONTEXT = "LL_LobbyCameraContext";

	protected LL_SpectatorCamera m_Camera;

	// GAME and DEBRIEFING belong to the character or the spectator camera.
	void UpdateForState(SCR_EGameModeState state)
	{
		if (state == SCR_EGameModeState.SLOTSELECTION || state == SCR_EGameModeState.BRIEFING)
		{
			Show();
		}
		else
		{
			Hide();
		}
	}

	void Show()
	{
		if (RplSession.Mode() == RplMode.Dedicated)
			return;

		if (SCR_PlayerController.GetLocalControlledEntity())
			return;

		if (m_Camera)
			return;

		// The spectator prefab has the same requirements and is already assigned on the
		// game mode entity.
		ResourceName prefab;
		LL_SpectatorManager spectatorManager = LL_SpectatorManager.GetInstance();
		if (spectatorManager)
			prefab = spectatorManager.GetCameraPrefab();

		if (prefab == "")
		{
			Print("[LL_Lobby] No camera prefab on LL_SpectatorManager — lobby keeps the engine's default view", LogLevel.WARNING);
			return;
		}

		Resource res = Resource.Load(prefab);
		if (!res || !res.IsValid())
		{
			Print(string.Format("[LL_Lobby] Lobby camera prefab failed to load: %1", prefab), LogLevel.WARNING);
			return;
		}

		vector transform[4];
		BuildTransform(transform);

		EntitySpawnParams params = new EntitySpawnParams();
		params.Transform = transform;

		IEntity cameraEntity = GetGame().SpawnEntityPrefab(res, GetGame().GetWorld(), params);
		if (!cameraEntity)
		{
			Print("[LL_Lobby] Lobby camera spawn failed", LogLevel.WARNING);
			return;
		}

		m_Camera = LL_SpectatorCamera.Cast(cameraEntity);
		if (!m_Camera)
		{
			Print("[LL_Lobby] Lobby camera prefab root class is not LL_SpectatorCamera — check the prefab", LogLevel.WARNING);
			SCR_EntityHelper.DeleteEntityAndChildren(cameraEntity);
			return;
		}

		// SCR_ManualCamera's init snaps to the previously active camera's transform.
		m_Camera.SetWorldTransform(transform);
		m_Camera.SetInputEnabled(false);
		GetGame().GetCameraManager().SetCamera(m_Camera);

		// The Game Master editor restores the controlled entity's camera on close, which
		// for an entity-less player is no camera at all.
		SCR_EditorManagerEntity editorManager = SCR_EditorManagerEntity.GetInstance();
		if (editorManager)
			editorManager.GetOnClosed().Insert(OnEditorClosed);

		GetGame().GetCallqueue().CallLater(KeepLobbyKeysAlive, 0, true);

		Print(string.Format("[LL_Lobby] Lobby camera placed at %1", transform[3].ToString()), LogLevel.NORMAL);
	}

	void Hide()
	{
		GetGame().GetCallqueue().Remove(KeepLobbyKeysAlive);
		GetGame().GetCallqueue().Remove(RestoreAfterEditor);

		if (!m_Camera)
			return;

		SCR_EditorManagerEntity editorManager = SCR_EditorManagerEntity.GetInstance();
		if (editorManager)
			editorManager.GetOnClosed().Remove(OnEditorClosed);

		// Hand the view over before deleting: the destructor's fallback picks the last
		// registered camera.
		m_Camera.TrySwitchToControlledEntityCamera();

		SCR_EntityHelper.DeleteEntityAndChildren(m_Camera);
		m_Camera = null;
	}

	// With the lobby menu closed (admin U-toggle) the player has no character and no
	// menu, so no input context is active and every key is dead. Vanilla's manual camera
	// only activates its context while input is enabled. Only while no menu is up.
	protected void KeepLobbyKeysAlive()
	{
		if (!m_Camera)
			return;

		MenuManager menuManager = GetGame().GetMenuManager();
		if (menuManager && menuManager.GetTopMenu())
			return;

		GetGame().GetInputManager().ActivateContext(INPUT_CONTEXT);
	}

	protected void BuildTransform(out vector transform[4])
	{
		BaseWorld world = GetGame().GetWorld();
		if (!world)
		{
			Math3D.MatrixIdentity4(transform);
			return;
		}

		vector mins, maxs;
		world.GetBoundBox(mins, maxs);

		float x = mins[0] - OUT_OF_REACH_MARGIN;
		float z = mins[2] - OUT_OF_REACH_MARGIN;
		vector from = Vector(x, Math.Max(world.GetSurfaceY(x, z), 0) + WORLD_HEIGHT, z);

		vector centre = (mins + maxs) * 0.5;
		vector to = Vector(centre[0], Math.Max(world.GetSurfaceY(centre[0], centre[2]), 0), centre[2]);

		LL_SpectatorCamera.LookAt(from, to, transform);
	}

	protected void OnEditorClosed()
	{
		// The editor finishes its own camera restore first.
		GetGame().GetCallqueue().CallLater(RestoreAfterEditor, 0, false);
	}

	protected void RestoreAfterEditor()
	{
		if (!m_Camera)
			return;

		GetGame().GetCameraManager().SetCamera(m_Camera);
	}
}
