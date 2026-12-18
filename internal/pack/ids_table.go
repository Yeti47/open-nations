// The id table, generated once from the English install's .odb and
// DV.idb names; TestPackIDsMatchInstall pins it.

package pack

// objectNames are the unit and building ids per faction layer (0..2),
// indexed by slot; "" marks a slot without a record.
var objectNames = [3][62]string{
	{
		"", "", "", "", "", "",
		"", "", "", "transporter", "foundress", "master_builder",
		"criminal", "diplomat", "cocoa_grower", "actress", "baker", "huntress",
		"landlady", "woodcutter", "newsgirl", "policewoman", "priestess", "scholar",
		"scout", "armorer", "saboteur", "miner", "merchant", "archer",
		"long_sword_fighter", "sword_fighter", "master_alchemist", "alchemist", "catapult", "cannon",
		"crossbows_woman", "dwellings", "large_dwelling", "barracks", "town_hall", "storehouse",
		"embassy", "weapons_plant", "confectionery", "cocoa_plantation", "laboratory", "library",
		"marketplace", "bank", "mine", "newsstand", "small_out_post", "large_out_post",
		"police_force", "school", "alchemists_burrow", "theater", "warriors_table", "temple",
		"look_out_tower", "arms_factory",
	},
	{
		"", "", "", "", "", "",
		"", "", "", "transporter", "city_founder", "master_builder",
		"criminal", "diplomat", "mushroom_grower", "animal_trainer", "juicer", "hunter",
		"landlord", "lumberjack", "newsman", "policeman", "priest", "scholar",
		"scout", "armorer", "saboteur", "stonecutter", "merchant", "archer",
		"hammers_man", "sword_fighter", "master_magician", "magician", "dragofiterus", "nectarus",
		"explodus", "dwelling", "large_dwelling", "barracks", "town_hall", "storehouse",
		"embassy", "training_farm", "juice_factory", "mushroom_farm", "laboratory", "library",
		"marketplace", "bank", "mine", "newsstand", "small_out_post", "large_out_post",
		"police_department", "school", "magicians_tower", "circus", "tavern", "temple",
		"look_out_tower", "arms_smithy",
	},
	{
		"", "", "", "", "", "",
		"", "", "", "transporter", "city_founder", "master_builder",
		"criminal", "diplomat", "maggot_keeper", "gladiator", "maggot_roller", "hunter",
		"master_of_orgies", "lumberjack", "town_crier", "policeman", "temple_disciples", "scholar",
		"scout", "iron_biter", "saboteur", "stonecutter", "merchant", "pyro",
		"berserker", "warrior", "conjurer", "god_worshipper", "spitpack", "brood_watch",
		"harak", "dwelling", "large_dwelling", "barracks", "town_hall", "storehouse",
		"embassy", "breeding_stable", "maggotist", "maggot_culturing", "laboratory", "cavern_of_wisdom",
		"marketplace", "bank", "mine", "lair_of_information", "small_out_post", "large_out_post",
		"police_department", "place_of_pupation", "place_of_worship", "arena", "hall_of_orgies", "temple",
		"look_out_tower", "arms_factory",
	},
}

// resourceNames are the layer-6 resources, slots 0..8.
var resourceNames = [9]string{"raw_material", "wood", "stone", "iron", "food", "weapons", "chocolate_cake", "mushroom_juice", "lollipop_maggots"}

// researchNames are the DV.idb research ids per faction, indexed by id.
var researchNames = [3][30]string{
	{
		"look_out_tower", "miner", "huntress", "agriculture", "embassy",
		"script", "storehouse", "cocoa_plantation", "warriors_table", "marketplace",
		"law", "newspaper", "barracks", "temple", "confectionery",
		"metallurgy", "small_out_post", "bank", "large_dwelling", "theater",
		"saboteur", "sword_fighter", "new_arms_technology", "alchemy", "long_sword_fighter",
		"crossbows_woman", "large_out_post", "master_alchemist", "cannon", "library",
	},
	{
		"look_out_tower", "lumberjack", "hunter", "agriculture", "embassy",
		"script", "storehouse", "mushroom_farm", "tavern", "marketplace",
		"law", "newspaper", "barracks", "temple", "distillery",
		"metallurgy", "small_out_post", "bank", "large_dwelling", "circus",
		"saboteur", "sword_fighter", "animal_farm", "magic", "hammers_man",
		"explodus", "large_out_post", "master_magician", "nectarus", "library",
	},
	{
		"look_out_tower", "lumberjack", "hunter", "agriculture", "embassy",
		"script", "storehouse", "maggot_culturing", "hall_of_orgies", "marketplace",
		"law", "news", "barracks", "temple", "maggotist",
		"metallurgy", "small_out_post", "bank", "large_dwelling", "arena",
		"saboteur", "warrior", "breeding_stable", "conjuration", "berserker",
		"harak", "large_out_post", "god_worshippers", "brood_watch", "cavern_of_wisdom",
	},
}
