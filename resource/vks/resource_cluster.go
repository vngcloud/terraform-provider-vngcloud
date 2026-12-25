package vks

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/antihax/optional"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/vngcloud/terraform-provider-vngcloud/client"
	"github.com/vngcloud/terraform-provider-vngcloud/client/vks"
)

func ResourceCluster() *schema.Resource {
	return &schema.Resource{
		SchemaVersion: 3,
		//MigrateState:  resourceClusterMigrateState,
		StateUpgraders: []schema.StateUpgrader{
			{
				Type:    resourceContainerClusterResourceV1().CoreConfigSchema().ImpliedType(),
				Upgrade: resourceClusterStateUpgradeV0,
				Version: 0,
			},
			{
				Type:    resourceContainerClusterResourceV2().CoreConfigSchema().ImpliedType(),
				Upgrade: resourceClusterStateUpgradeV1,
				Version: 1,
			},
			{
				Type:    resourceContainerClusterResourceV3().CoreConfigSchema().ImpliedType(),
				Upgrade: resourceClusterStateUpgradeV2,
				Version: 2,
			},
		},

		Create:        resourceClusterCreate,
		Read:          resourceClusterRead,
		Update:        resourceClusterUpdate,
		Delete:        resourceClusterDelete,
		CustomizeDiff: resourceClusterCustomizeDiff,
		Importer: &schema.ResourceImporter{
			State: func(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
				cli := m.(*client.Client)
				_, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdGet(context.TODO(), d.Id(), nil)
				if CheckErrorResponse(httpResponse) {
					responseBody := GetResponseBody(httpResponse)
					errResponse := fmt.Errorf("request fail with errMsg: %s", responseBody)
					return nil, errResponse
				}
				resourceClusterRead(d, m)
				return []*schema.ResourceData{d}, nil
			},
		},
		Schema: map[string]*schema.Schema{
			"name": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"config": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: true,
			},
			"version": {
				Type:     schema.TypeString,
				Optional: true,
				// DefaultFunc: func() (interface{}, error) {
				// 	return fetchByKey("k8s_version")
				// },
				Computed: true,
			},
			"white_list_node_cidr": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"enable_private_cluster": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				DefaultFunc: func() (interface{}, error) {
					return false, nil
				},
			},
			"enable_service_endpoint": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				DefaultFunc: func() (interface{}, error) {
					return true, nil
				},
			},
			// No Default: with ForceNew, changing it would replace clusters that omit the field.
			"network_type": {
				Type:     schema.TypeString,
				Optional: true,
				Computed: true,
				ForceNew: true,
			},
			"vpc_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"subnet_id": {
				Type:     schema.TypeString,
				Optional: true,
				// Computed: Read always mirrors the backend-resolved subnetId (== listSubnetIds[0])
				// into state even when the user only configures list_subnet_ids. Without Computed,
				// Terraform treats an unconfigured subnet_id as "must be empty" and forces a replace.
				Computed:      true,
				ForceNew:      true,
				ConflictsWith: []string{"list_subnet_ids"},
			},
			"cidr": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"enabled_load_balancer_plugin": {
				Type:     schema.TypeBool,
				Optional: true,
				Default:  true,
			},
			"enabled_block_store_csi_plugin": {
				Type:     schema.TypeBool,
				Optional: true,
				Default:  true,
			},
			// Backend-owned since issue 30917: for CILIUM_NATIVE_ROUTING the Create Cluster API no longer
			// accepts this input — the backend auto-selects the secondary subnet from the primary subnet and
			// ignores any client value. Kept Optional (so existing configs that still list it don't error) but
			// Computed (state is populated from the API), and NOT ForceNew (a mismatch between a stale config
			// value and the auto-selected value must never force a cluster replacement).
			"secondary_subnets": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"node_netmask_size": {
				Type:         schema.TypeInt,
				Optional:     true,
				ForceNew:     true,
				Default:      25,
				ValidateFunc: validation.IntBetween(17, 26),
			},
			"node_group": {
				Type:     schema.TypeList,
				Optional: true,
				// Computed: true,
				ForceNew: true,
				Elem: &schema.Resource{
					Schema: MergeSchemas(
						schemaNodeGroup,
						map[string]*schema.Schema{
							"node_group_id": {
								Type:     schema.TypeString,
								Computed: true,
							},
							// Overrides schemaNodeGroup["taint"] (TypeSet) — see inlineNodeGroupTaintSchema.
							"taint": inlineNodeGroupTaintSchema,
						}),
				},
			},
			"auto_upgrade_config": {
				Type:     schema.TypeList,
				MaxItems: 1,
				Optional: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"weekdays": {
							Type:     schema.TypeString,
							Required: true,
						},
						"time": {
							Type:     schema.TypeString,
							Required: true,
						},
					},
				},
			},
			"release_channel": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: true,
				Computed: true,
			},
			"poc": {
				Type:     schema.TypeBool,
				Optional: true,
				Computed: true,
			},
			"az_strategy": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "SINGLE",
				ValidateFunc: validation.StringInSlice([]string{"SINGLE", "MULTI"}, false),
				ForceNew:     true,
				Description:  "Availability zone strategy: SINGLE or MULTI. Default is SINGLE.",
			},
			"list_subnet_ids": {
				Type:     schema.TypeList,
				Optional: true,
				// Computed: symmetric with subnet_id — Read now mirrors both fields unconditionally
				// (backend #30753 always returns both), so a config declaring only subnet_id must not
				// see list_subnet_ids as drifted/forced-empty.
				Computed: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				ForceNew:      true,
				ConflictsWith: []string{"subnet_id"},
				Description:   "List of subnet IDs, required if az_strategy is MULTI.",
			},
			"auto_healing_config": {
				Type:     schema.TypeList,
				MaxItems: 1,
				Optional: true,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"enable_auto_healing": {
							Type:     schema.TypeBool,
							Required: true,
						},
						"max_unhealthy": {
							Type:     schema.TypeString,
							Optional: true,
							ExactlyOneOf: []string{
								"auto_healing_config.0.max_unhealthy",
								"auto_healing_config.0.unhealthy_range",
							},
						},
						"unhealthy_range": {
							Type:     schema.TypeString,
							Optional: true,
							ExactlyOneOf: []string{
								"auto_healing_config.0.max_unhealthy",
								"auto_healing_config.0.unhealthy_range",
							},
						},
						"timeout_unhealthy": {
							Type:     schema.TypeInt,
							Optional: true,
							Computed: true,
						},
						"remediation_timeout": {
							Type:     schema.TypeInt,
							Computed: true,
						},
					},
				},
			},
			"logging_config": {
				Type:     schema.TypeList,
				MaxItems: 1,
				Optional: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						// Required to mirror the API (@NotNull). Set to false to disable logging.
						"enabled": {
							Type:     schema.TypeBool,
							Required: true,
						},
						"type": {
							Type:         schema.TypeString,
							Required:     true,
							ValidateFunc: validation.StringInSlice([]string{"OPENSEARCH", "KAFKA"}, false),
						},
						// Required (>=1): the API rejects an empty component list.
						"components": {
							Type:     schema.TypeSet,
							Required: true,
							MinItems: 1,
							Elem: &schema.Schema{
								Type: schema.TypeString,
								ValidateFunc: validation.StringInSlice(
									[]string{"AUDIT", "API_SERVER", "CONTROLLER_MANAGER", "SCHEDULER"}, false),
							},
						},
						// OpenSearch sink.
						"opensearch_cluster_id": {
							Type:     schema.TypeString,
							Optional: true,
						},
						"username": {
							Type:     schema.TypeString,
							Optional: true,
						},
						// Write-only: the API never returns password, so it is preserved from prior
						// state on Read to avoid perpetual drift.
						"password": {
							Type:      schema.TypeString,
							Optional:  true,
							Sensitive: true,
						},
						// Kafka sink.
						"kafka_cluster_id": {
							Type:     schema.TypeString,
							Optional: true,
						},
						"kafka_user_id": {
							Type:     schema.TypeString,
							Optional: true,
						},
						"authen_mode": {
							Type:         schema.TypeString,
							Optional:     true,
							ValidateFunc: validation.StringInSlice([]string{"SASL", "MTLS"}, true),
							// API returns authenMode lowercase (sasl/mtls) while input is uppercase;
							// treat them as equal to avoid a spurious diff.
							DiffSuppressFunc: func(k, oldVal, newVal string, d *schema.ResourceData) bool {
								return strings.EqualFold(oldVal, newVal)
							},
						},
					},
				},
			},
		},
	}
}
func resourceClusterStateRefreshFunc(cli *client.Client, clusterID string) resource.StateRefreshFunc {
	return func() (interface{}, string, error) {
		resp, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdGet(context.TODO(), clusterID, nil)
		if httpResponse.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("Error : %s", GetResponseBody(httpResponse))
		}
		log.Printf("-------------------------------------\n")
		log.Printf("%s\n", redactedClusterJSON(resp))
		log.Printf("-------------------------------------\n")
		cluster := resp
		return cluster, cluster.Status, nil
	}
}

const defaultNetworkType = "CILIUM_OVERLAY"

// Network types accepted for new clusters; existing clusters may still run a retired one.
var creatableNetworkTypes = []string{"CILIUM_OVERLAY", "CILIUM_NATIVE_ROUTING"}

func applyDefaultNetworkType(d *schema.ResourceData) error {
	if _, ok := d.GetOk("network_type"); ok {
		return nil
	}
	return d.Set("network_type", defaultNetworkType)
}

func validateNetworkTypeForCreate(networkType string) error {
	if networkType == "" { // omitted, or not known until apply
		return nil
	}
	for _, allowed := range creatableNetworkTypes {
		if networkType == allowed {
			return nil
		}
	}
	return fmt.Errorf("network_type %q is not available for new clusters, use one of: %s",
		networkType, strings.Join(creatableNetworkTypes, ", "))
}

func resourceClusterCreate(d *schema.ResourceData, m interface{}) error {
	cli := m.(*client.Client)

	if err := applyDefaultNetworkType(d); err != nil {
		return err
	}

	_, hasVersion := d.GetOk("version")
	versionKey := ""

	if cli.VksClient.Config().BasePath == "https://vks-han-1.api.vngcloud.vn" {
		versionKey = "han01_k8s_version"
	} else {
		versionKey = "k8s_version"
	}

	if !hasVersion {
		res, _ := fetchByKey(versionKey)
		imageId := res.(string)
		d.Set("version", imageId)
	}

	createNodeGroupRequests, errNodeGroup := expandNodeGroupForCreating(d.Get("node_group").([]interface{}), d, m)
	if errNodeGroup != nil {
		return errNodeGroup
	}
	autoUpgradeConfig, errorUpgradeConfig := getAuToUpgradeConfig(d.Get("auto_upgrade_config").([]interface{}))
	if errorUpgradeConfig != nil {
		return errorUpgradeConfig
	}

	listSubnetIds, errListSubnetIds := getListSubnetIds(d.Get("list_subnet_ids").([]interface{}))
	if errListSubnetIds != nil {
		return errListSubnetIds
	}
	azStrategy := d.Get("az_strategy").(string)
	// subnetId is deprecated (#30753): fold it into listSubnetIds only for the SINGLE path (its
	// intended backward-compat case). Do NOT fold under MULTI — backend has an explicit guard that
	// returns "listSubnetIds is required when azStrategy is MULTI" for a MULTI + subnetId-only
	// request; folding here would turn that into a populated 1-element list and misroute it into the
	// zone-diversity error path instead of that clearer, purpose-built message.
	if len(listSubnetIds) == 0 && azStrategy != "MULTI" {
		if subnetId := d.Get("subnet_id").(string); subnetId != "" {
			listSubnetIds = []string{subnetId}
		}
	}

	autoHealingConfig := getAutoHealingConfig(d.Get("auto_healing_config").([]interface{}))

	loggingConfig := getLoggingConfig(d.Get("logging_config").([]interface{}))

	createClusterRequest := vks.CreateClusterComboDto{
		Name:                   d.Get("name").(string),
		Description:            d.Get("description").(string),
		Version:                d.Get("version").(string),
		EnablePrivateCluster:   d.Get("enable_private_cluster").(bool),
		EnabledServiceEndpoint: d.Get("enable_service_endpoint").(bool),
		NetworkType:            d.Get("network_type").(string),
		VpcId:                  d.Get("vpc_id").(string),
		// SubnetId omitted intentionally (#30753): deprecated, folded into ListSubnetIds above.
		Cidr:                       d.Get("cidr").(string),
		EnabledLoadBalancerPlugin:  d.Get("enabled_load_balancer_plugin").(bool),
		EnabledBlockStoreCsiPlugin: d.Get("enabled_block_store_csi_plugin").(bool),
		// secondary_subnets omitted intentionally: backend-owned since issue 30917 (auto-selected for
		// CILIUM_NATIVE_ROUTING, ignored on input). NodeNetmaskSize is still sent — backend uses it to filter.
		NodeNetmaskSize:   int32(d.Get("node_netmask_size").(int)),
		NodeGroups:        createNodeGroupRequests,
		AutoUpgradeConfig: autoUpgradeConfig,
		AutoHealingConfig: autoHealingConfig,
		LoggingConfig:     loggingConfig,
		ReleaseChannel:    d.Get("release_channel").(string),
		AzStrategy:        azStrategy,
		ListSubnetIds:     listSubnetIds,
	}

	request := vks.V1ClusterControllerApiV1ClustersPostOpts{
		Body: optional.NewInterface(createClusterRequest),
	}

	_, hasPoc := d.GetOk("poc")
	if hasPoc && d.Get("poc").(bool) {
		request.Poc = optional.NewBool(true)
	}

	resp, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersPost(context.TODO(), &request)

	if CheckErrorResponse(httpResponse) {
		responseBody := GetResponseBody(httpResponse)
		errResponse := fmt.Errorf("request fail with errMsg: %s", responseBody)
		return errResponse
	}
	respJSON, _ := json.Marshal(resp)
	log.Printf("-------------------------------------\n")
	log.Printf("%s\n", string(respJSON))
	log.Printf("-------------------------------------\n")

	stateConf := &resource.StateChangeConf{
		Pending:    CREATING,
		Target:     ACTIVE,
		Refresh:    resourceClusterStateRefreshFunc(cli, resp.Id),
		Timeout:    180 * time.Minute,
		Delay:      10 * time.Second,
		MinTimeout: 1 * time.Second,
	}
	_, err := stateConf.WaitForState()
	if err != nil {
		return fmt.Errorf("error waiting for create cluster (%s) %s", resp.Id, err)
	}
	if len(createNodeGroupRequests) > 0 {
		stateConf = &resource.StateChangeConf{
			Pending:    CREATING,
			Target:     ACTIVE,
			Refresh:    resourceNodeGroupForClusterStateRefreshFunc(cli, resp.Id),
			Timeout:    180 * time.Minute,
			Delay:      10 * time.Second,
			MinTimeout: 1 * time.Second,
		}
		log.Printf("Node group size >0.................")
		_, err := stateConf.WaitForState()
		if err != nil {
			return fmt.Errorf("error waiting for create cluster (%s) %s", resp.Id, err)
		}
		updateNodeGroupData(cli, d, resp.Id)
	}
	d.SetId(resp.Id)

	return resourceClusterRead(d, m)
}

func updateNodeGroupData(cli *client.Client, d *schema.ResourceData, clusterId string) error {
	nodeGroups := d.Get("node_group").([]interface{})
	updatedNodeGroups := make([]interface{}, len(nodeGroups))
	resp, httpResponse, _ := cli.VksClient.V1NodeGroupControllerApi.V1ClustersClusterIdNodeGroupsGet(context.TODO(), clusterId, nil)
	if httpResponse.StatusCode != http.StatusOK {
		return fmt.Errorf("Error : %s", GetResponseBody(httpResponse))
	}
	respJSON, _ := json.Marshal(resp)
	log.Printf("-------------------------------------\n")
	log.Printf("%s\n", string(respJSON))
	log.Printf("-------------------------------------\n")
	clusterNodeGroups := resp.Items
	for i, ng := range nodeGroups {
		nodeGroup := ng.(map[string]interface{})
		clusterNodeGroup := clusterNodeGroups[len(clusterNodeGroups)-i-1]
		// Set the value for a specific field
		upgradeConfig := nodeGroup["upgrade_config"].([]interface{})
		clusterNodeGroupDetail, httpResponse, _ := cli.VksClient.V1NodeGroupControllerApi.V1ClustersClusterIdNodeGroupsNodeGroupIdGet(context.TODO(), clusterId, clusterNodeGroup.Id, nil)
		if httpResponse.StatusCode != http.StatusOK {
			return fmt.Errorf("Error : %s", GetResponseBody(httpResponse))
		}
		if len(upgradeConfig) == 0 {
			upgradeConfig := []interface{}{
				map[string]interface{}{
					"strategy":        clusterNodeGroupDetail.UpgradeConfig.Strategy,
					"max_surge":       clusterNodeGroupDetail.UpgradeConfig.MaxSurge,
					"max_unavailable": clusterNodeGroupDetail.UpgradeConfig.MaxUnavailable,
				},
			}
			nodeGroup["upgrade_config"] = upgradeConfig
		}
		nodeGroup["node_group_id"] = clusterNodeGroupDetail.Id
		nodeGroup["subnet_id"] = clusterNodeGroupDetail.SubnetId
		nodeGroup["image_id"] = clusterNodeGroupDetail.ImageId
		nodeGroup["kubernetes_version"] = clusterNodeGroupDetail.KubernetesVersion
		nodeGroup["os"] = clusterNodeGroupDetail.ImageOS
		if nodeGroup["num_nodes"] != nil && int32(nodeGroup["num_nodes"].(int)) != -1 {
			log.Printf("num_nodes !=nil\n")
		} else {
			nodeGroup["num_nodes"] = clusterNodeGroup.NumNodes
		}

		// Import labels
		if clusterNodeGroupDetail.Labels != nil {
			nodeGroup["labels"] = clusterNodeGroupDetail.Labels
		}

		// Import taints
		if clusterNodeGroupDetail.Taints != nil {
			taints := make([]interface{}, len(clusterNodeGroupDetail.Taints))
			for j, taint := range clusterNodeGroupDetail.Taints {
				taints[j] = map[string]interface{}{
					"key":    taint.Key,
					"value":  taint.Value,
					"effect": taint.Effect,
				}
			}
			nodeGroup["taint"] = taints
		}

		// Import tags
		if clusterNodeGroupDetail.Tags != nil {
			nodeGroup["tags"] = clusterNodeGroupDetail.Tags
		}

		updatedNodeGroups[i] = nodeGroup
	}

	// Update the node_group field with the modified values
	if err := d.Set("node_group", updatedNodeGroups); err != nil {
		return fmt.Errorf("error setting node_group: %s", err)
	}

	return nil
}

func expandNodeGroupForCreating(node_group []interface{}, d *schema.ResourceData, m interface{}) ([]vks.CreateNodeGroupDto, error) {
	if len(node_group) == 0 {
		log.Printf("node_group 0\n")
		return []vks.CreateNodeGroupDto{}, nil
	} else if node_group[0] == nil {
		log.Printf("node_group nil\n")
		return []vks.CreateNodeGroupDto{}, nil
	}
	createNodeGroupRequests := make([]vks.CreateNodeGroupDto, len(node_group))
	for i, ng := range node_group {
		nodeGroup, ok := ng.(map[string]interface{})
		if !ok {
			log.Fatalf("Element at index %d is not a map", i)
		}
		networkType := d.Get("network_type").(string)
		if networkType == "CILIUM_NATIVE_ROUTING" && (nodeGroup["secondary_subnets"] == nil || len(nodeGroup["secondary_subnets"].([]interface{})) == 0) {
			return nil, fmt.Errorf("secondary_subnets is required when cluster network type is set to CILIUM_NATIVE_ROUTING")
		}

		if nodeGroup["subnet_id"] == nil || nodeGroup["subnet_id"] == "" {
			subnetId := d.Get("subnet_id").(string)
			if subnetId == "" {
				// Cluster configured via list_subnet_ids only (no singular subnet_id) — fall back to
				// the first configured subnet, mirroring the backend's own inheritance rule (first
				// resolved subnet, #30753 point 4) since the cluster doesn't exist yet to query its
				// resolved value.
				if listSubnetIds, ok := d.Get("list_subnet_ids").([]interface{}); ok && len(listSubnetIds) > 0 {
					if s, ok := listSubnetIds[0].(string); ok {
						subnetId = s
					}
				}
			}
			nodeGroup["subnet_id"] = subnetId
		}

		setDefaultValueByZoneForNodeGroup(nodeGroup, m, d.Get("vpc_id").(string))

		createNodeGroupRequest, errNodeGroup := getCreateNodeGroupRequestForCluster(nodeGroup)
		if errNodeGroup != nil {
			return nil, errNodeGroup
		}
		createNodeGroupRequests[i] = createNodeGroupRequest
	}
	nodeGroupsJson, _ := json.Marshal(createNodeGroupRequests)
	log.Printf("%s\n", string(nodeGroupsJson))
	return createNodeGroupRequests, nil
}

func setDefaultValueByZoneForNodeGroup(nodeGroup map[string]interface{}, m interface{}, vpcId string) error {
	cli := m.(*client.Client)

	flavorId := nodeGroup["flavor_id"]
	diskType := nodeGroup["disk_type"]

	if flavorId == nil || flavorId.(string) == "" || diskType == nil || diskType.(string) == "" {
		workspaceRes, httpResponse, _ := cli.VksClient.V1WorkspaceControllerApi.V1WorkspaceGet(context.TODO(), nil)
		if CheckErrorResponse(httpResponse) {
			responseBody := GetResponseBody(httpResponse)
			return fmt.Errorf("request fail with errMsg: %s", responseBody)
		}

		subnetId := nodeGroup["subnet_id"].(string)
		subnetRes, httpResponse, _ := cli.VserverClient.SubnetRestControllerApi.GetSubnetByIdUsingGET(context.TODO(), vpcId, workspaceRes.ProjectId, subnetId)
		if CheckErrorResponse(httpResponse) {
			responseBody := GetResponseBody(httpResponse)
			return fmt.Errorf("request fail with errMsg: %s", responseBody)
		}
		flavorIdKey := ""
		diskTypeKey := ""
		if cli.VksClient.Config().BasePath == "https://vks-han-1.api.vngcloud.vn" {
			flavorIdKey = "han01_1a_flavor_id"
			diskTypeKey = "han01_1a_volume_type_id"
		} else {
			if subnetRes.Zone.Uuid == "HCM03-1A" {
				flavorIdKey = "flavor_id"
				diskTypeKey = "volume_type_id"
			} else if subnetRes.Zone.Uuid == "HCM03-1B" {
				flavorIdKey = "hcm03_1b_flavor_id"
				diskTypeKey = "hcm03_1b_volume_type_id"
			} else {
				flavorIdKey = "hcm03_1c_flavor_id"
				diskTypeKey = "hcm03_1c_volume_type_id"
			}
		}
		if flavorId == nil || flavorId.(string) == "" {
			res, _ := fetchByKey(flavorIdKey)
			nodeGroup["flavor_id"] = res.(string)
		}
		if diskType == nil || diskType.(string) == "" {
			res, _ := fetchByKey(diskTypeKey)
			nodeGroup["disk_type"] = res.(string)
		}
	}

	return nil
}

func resourceClusterRead(d *schema.ResourceData, m interface{}) error {
	clusterID := d.Id()
	cli := m.(*client.Client)
	resp, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdGet(context.TODO(), clusterID, nil)
	if httpResponse.StatusCode == http.StatusNotFound {
		d.SetId("")
		return nil
	}
	if CheckErrorResponse(httpResponse) {
		responseBody := GetResponseBody(httpResponse)
		errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
		return errorResponse
	}
	log.Printf("-------------------------------------\n")
	log.Printf("%s\n", redactedClusterJSON(resp))
	log.Printf("-------------------------------------\n")
	cluster := resp
	d.Set("version", cluster.Version)
	whiteListNodeCIDRRequest := d.Get("white_list_node_cidr").([]interface{})
	var whiteListNodeCIDR []string
	for _, s := range whiteListNodeCIDRRequest {
		whiteListNodeCIDR = append(whiteListNodeCIDR, s.(string))
	}
	var whiteListCIDRCluster []string
	for _, whiteList := range cluster.WhitelistNodeCIDRs {
		whiteListCIDRCluster = append(whiteListCIDRCluster, whiteList)
	}
	if !CheckListStringEqual(whiteListNodeCIDR, whiteListCIDRCluster) {
		d.Set("white_list_node_cidr", whiteListCIDRCluster)
	}
	if resp.NetworkType == "CILIUM_NATIVE_ROUTING" {
		// secondary_subnets is backend-owned since issue 30917: always mirror the auto-selected value
		// from the API into state (it is a Computed attribute, not a user input anymore).
		d.Set("secondary_subnets", resp.SecondarySubnets)
		d.Set("node_netmask_size", resp.NodeNetmaskSize)
	} else {
		d.Set("cidr", cluster.Cidr)
	}
	d.Set("vpc_id", cluster.VpcId)
	azStrategy := cluster.AzStrategy
	if azStrategy == "" {
		azStrategy = "SINGLE"
	}
	d.Set("az_strategy", azStrategy)

	// Backend (#30753) always returns both subnetId and listSubnetIds regardless of az_strategy
	// (subnetId == listSubnetIds[0]). Mirror both into state unconditionally so a config using only
	// one of the two fields still sees the other's resolved value instead of a null.
	listSubnetIds := cluster.ListSubnetIds
	subnetId := cluster.SubnetId
	if len(listSubnetIds) == 0 && subnetId != "" {
		// Legacy backend / legacy cluster: response only carries subnetId.
		listSubnetIds = []string{subnetId}
	}
	if subnetId == "" && len(listSubnetIds) > 0 {
		// subnetId is @Deprecated; once the backend drops it from the response entirely, derive it
		// from listSubnetIds[0] (backend guarantees subnetId == listSubnetIds[0]).
		subnetId = listSubnetIds[0]
	}
	d.Set("subnet_id", subnetId)
	d.Set("list_subnet_ids", listSubnetIds)
	d.Set("network_type", cluster.NetworkType)
	d.Set("name", cluster.Name)
	d.Set("enabled_load_balancer_plugin", cluster.EnabledLoadBalancerPlugin)
	d.Set("enabled_block_store_csi_plugin", cluster.EnabledBlockStoreCsiPlugin)
	d.Set("enable_private_cluster", cluster.EnablePrivateCluster)
	d.Set("release_channel", cluster.ReleaseChannel)
	if resp.AutoUpgradeConfig != nil {
		autoUpgradeConfig := []interface{}{
			map[string]interface{}{
				"weekdays": resp.AutoUpgradeConfig.Weekdays,
				"time":     resp.AutoUpgradeConfig.Time,
			},
		}
		d.Set("auto_upgrade_config", autoUpgradeConfig)
	} else {
		d.Set("auto_upgrade_config", nil)
	}
	if resp.AutoHealingConfig != nil {
		cfg := resp.AutoHealingConfig
		healingConfig := map[string]interface{}{
			"enable_auto_healing": cfg.EnableAutoHealing,
			"max_unhealthy":       "",
			"unhealthy_range":     "",
			"timeout_unhealthy":   int(cfg.TimeoutUnhealthy),
		}
		if cfg.RemediationTimeout != nil {
			healingConfig["remediation_timeout"] = int(*cfg.RemediationTimeout)
		}
		// API must return exactly one of these fields; if both are present, max_unhealthy takes precedence.
		if cfg.MaxUnhealthy != "" {
			healingConfig["max_unhealthy"] = cfg.MaxUnhealthy
			if cfg.UnhealthyRange != "" {
				log.Printf("[WARN] resourceClusterRead: auto_healing_config returned both max_unhealthy and unhealthy_range from API; max_unhealthy takes precedence")
			}
		} else if cfg.UnhealthyRange != "" {
			healingConfig["unhealthy_range"] = cfg.UnhealthyRange
		}
		d.Set("auto_healing_config", []interface{}{healingConfig})
	} else {
		// BE #31050: GET may now return autoHealingConfig=null (omitted on create);
		// clear state so it matches the API, consistent with auto_upgrade_config above.
		d.Set("auto_healing_config", nil)
	}
	// The backend is asymmetric about disabled logging: creating with enabled=false
	// persists nothing (GET returns null), while disabling an existing config via PATCH
	// leaves an enabled=false entity (GET returns the object). To converge in every
	// case we consult what the practitioner still declares.
	configList := d.Get("logging_config").([]interface{})
	configHasLoggingBlock := len(configList) > 0
	configLoggingEnabled := false
	if configHasLoggingBlock && configList[0] != nil {
		configLoggingEnabled, _ = configList[0].(map[string]interface{})["enabled"].(bool)
	}
	switch {
	case resp.LoggingConfig != nil && (resp.LoggingConfig.Enabled || configHasLoggingBlock):
		// Server has an entity that is either enabled, or disabled-but-still-declared.
		// Reflect it faithfully (including the real enabled flag) so drift is detected.
		lc := resp.LoggingConfig
		loggingConfig := map[string]interface{}{
			"enabled":               lc.Enabled,
			"type":                  lc.Type_,
			"opensearch_cluster_id": lc.OpensearchClusterId,
			"username":              lc.Username,
			"kafka_cluster_id":      lc.KafkaClusterId,
			"kafka_user_id":         lc.KafkaUserId,
			// Stored raw; the DiffSuppressFunc handles the uppercase/lowercase mismatch.
			"authen_mode": lc.AuthenMode,
			"components":  lc.Components,
			// Password is write-only (never returned by the API). Preserve the value
			// already in state so d.Set does not clobber it to "" and cause drift.
			"password": d.Get("logging_config.0.password"),
		}
		d.Set("logging_config", []interface{}{loggingConfig})
	case resp.LoggingConfig == nil && configHasLoggingBlock && !configLoggingEnabled:
		// Declared with enabled=false: the backend persists nothing for a disabled config,
		// so keep the practitioner's disabled block untouched to stay convergent.
	default:
		// Covers: never configured; disabled by removing the block; and the case where the
		// practitioner declares enabled=true but the server has nothing (e.g. the logging
		// feature is not enabled for the account, so the backend silently drops it). Emptying
		// state surfaces the last case as a visible diff instead of hiding a non-functional config.
		d.Set("logging_config", nil)
	}
	log.Printf("GetConfig\n")
	configResp, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdKubeconfigGet(context.TODO(), clusterID, nil)
	log.Printf("-------------------------------------\n")
	log.Printf("status %s\n", string(httpResponse.Status))
	log.Printf("-------------------------------------\n")
	aaa, _ := json.Marshal(configResp)
	log.Printf("config %s\n", string(aaa))

	if !CheckErrorResponse(httpResponse) {
		log.Printf("SetConfig\n")
		kubeConfig := configResp.KubeConfig
		if kubeConfig == "" {
			kubeConfig = "Please visit the VKS portal to retrieve Kubeconfig."
		}
		d.Set("config", kubeConfig)
	}
	d.Set("poc", cluster.Poc)

	updateNodeGroupData(cli, d, clusterID)
	return nil
}

func resourceClusterUpdate(d *schema.ResourceData, m interface{}) error {
	cli := m.(*client.Client)
	timeout := d.Timeout(schema.TimeoutUpdate)

	// Several update steps are async: the backend accepts the request, moves the cluster to
	// WAITING_UPDATE/UPDATING, and a worker settles it back to ACTIVE. A subsequent step is
	// rejected with 409 while the cluster is not ACTIVE. So when a single apply changes multiple
	// fields, wait for the cluster to be ACTIVE before each step.
	step := func(changed bool, fn func(*schema.ResourceData, interface{}) error) error {
		if !changed {
			return nil
		}
		if err := waitClusterActive(cli, d.Id(), timeout); err != nil {
			return err
		}
		return fn(d, m)
	}

	if err := step(d.HasChange("auto_upgrade_config"), updateAutoUpgradeConfig); err != nil {
		return err
	}
	if err := step(d.HasChange("auto_healing_config"), updateAutoHealingConfig); err != nil {
		return err
	}
	if err := step(d.HasChange("logging_config"), updateLoggingConfig); err != nil {
		return err
	}
	if err := step(d.HasChange("white_list_node_cidr") || d.HasChange("version") ||
		d.HasChange("enabled_load_balancer_plugin") || d.HasChange("enabled_block_store_csi_plugin"),
		updateCluster); err != nil {
		return err
	}
	if err := step(d.HasChange("node_group"), changeNodeGroup); err != nil {
		return err
	}
	if d.HasChange("poc") {
		if d.Get("poc").(bool) {
			return fmt.Errorf("Cannot change poc from false to true")
		}
		if err := step(true, stopPoc); err != nil {
			return err
		}
	}
	return resourceClusterRead(d, m)
}

// waitClusterActive blocks until the cluster settles to ACTIVE from any async-update
// transition, so the next mutation is not rejected with 409.
func waitClusterActive(cli *client.Client, clusterID string, timeout time.Duration) error {
	stateConf := &resource.StateChangeConf{
		Pending:    PENDING_UPDATE,
		Target:     ACTIVE,
		Refresh:    resourceClusterStateRefreshFunc(cli, clusterID),
		Timeout:    timeout,
		Delay:      0, // backend sets WAITING_UPDATE synchronously before returning 202
		MinTimeout: 5 * time.Second,
	}
	_, err := stateConf.WaitForState()
	return err
}

// redactedClusterJSON marshals the cluster detail for logging with the write-only logging
// password removed, per the "no credential logging" rule. The API contractually never returns
// the password, so this is defense-in-depth against a future backend that echoes it.
func redactedClusterJSON(resp vks.ClusterDetailDto) string {
	if resp.LoggingConfig != nil && resp.LoggingConfig.Password != "" {
		lc := *resp.LoggingConfig // copy so the response used later is not mutated
		lc.Password = ""
		resp.LoggingConfig = &lc
	}
	respJSON, _ := json.Marshal(resp)
	return string(respJSON)
}

func stopPoc(d *schema.ResourceData, m interface{}) error {
	cli := m.(*client.Client)
	httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdStopPocPost(context.TODO(), d.Id())
	if CheckErrorResponse(httpResponse) {
		responseBody := GetResponseBody(httpResponse)
		errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
		oldPoc, _ := d.GetChange("poc")
		d.Set("poc", oldPoc)
		return errorResponse
	}
	return resourceClusterRead(d, m)
}

func updateAutoUpgradeConfig(d *schema.ResourceData, m interface{}) error {
	autoUpgradeConfig, errorUpgradeConfig := getAuToUpgradeConfig(d.Get("auto_upgrade_config").([]interface{}))
	if errorUpgradeConfig != nil {
		return errorUpgradeConfig
	}
	cli := m.(*client.Client)
	if autoUpgradeConfig != nil {
		request := vks.V1ClusterControllerApiV1ClustersClusterIdPutAutoUpgradeConfigOpts{
			Body: optional.NewInterface(autoUpgradeConfig),
		}
		_, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdPutAutoUpgradeConfig(context.TODO(), d.Id(), &request)
		if CheckErrorResponse(httpResponse) {
			responseBody := GetResponseBody(httpResponse)
			errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
			oldAutoUpgradeConfig, _ := d.GetChange("auto_upgrade_config")
			d.Set("auto_upgrade_config", oldAutoUpgradeConfig)
			return errorResponse
		}
	} else {
		request := vks.V1ClusterControllerApiV1ClustersClusterIdDeleteAutoUpgradeConfigOpts{}
		_, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdDeleteAutoUpgradeConfig(context.TODO(), d.Id(), &request)
		if CheckErrorResponse(httpResponse) {
			responseBody := GetResponseBody(httpResponse)
			errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
			oldAutoUpgradeConfig, _ := d.GetChange("auto_upgrade_config")
			d.Set("auto_upgrade_config", oldAutoUpgradeConfig)
			return errorResponse
		}
	}
	return resourceClusterRead(d, m)
}

func updateAutoHealingConfig(d *schema.ResourceData, m interface{}) error {
	autoHealingList := d.Get("auto_healing_config").([]interface{})
	if len(autoHealingList) == 0 || autoHealingList[0] == nil {
		return nil
	}
	cfg := autoHealingList[0].(map[string]interface{})

	body := map[string]interface{}{
		"enableAutoHealing": cfg["enable_auto_healing"].(bool),
	}
	if v, ok := cfg["timeout_unhealthy"].(int); ok && v > 0 {
		body["timeoutUnhealthy"] = int32(v)
	}
	if v, ok := cfg["max_unhealthy"].(string); ok && v != "" {
		body["maxUnhealthy"] = v
	} else if v, ok := cfg["unhealthy_range"].(string); ok && v != "" {
		body["unhealthyRange"] = v
	}
	cli := m.(*client.Client)
	request := vks.V1ClusterControllerApiV1ClustersClusterIdPatchAutoHealingConfigOpts{
		Body: optional.NewInterface(body),
	}
	_, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdPatchAutoHealingConfig(context.TODO(), d.Id(), &request)
	if CheckErrorResponse(httpResponse) {
		responseBody := GetResponseBody(httpResponse)
		errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
		oldAutoHealingConfig, _ := d.GetChange("auto_healing_config")
		d.Set("auto_healing_config", oldAutoHealingConfig)
		return errorResponse
	}
	return resourceClusterRead(d, m)
}

// updateLoggingConfig applies changes to the logging_config block via the dedicated
// PATCH endpoint. PATCH has merge semantics (unsent fields keep their prior value),
// so we send only the fields that make up the desired state. Removing the block
// entirely disables logging.
func updateLoggingConfig(d *schema.ResourceData, m interface{}) error {
	cli := m.(*client.Client)

	body := map[string]interface{}{}
	loggingList := d.Get("logging_config").([]interface{})
	if len(loggingList) == 0 || loggingList[0] == nil {
		// Block removed from config → disable logging.
		body["enabled"] = false
	} else {
		cfg := loggingList[0].(map[string]interface{})
		body["enabled"] = cfg["enabled"].(bool)
		if v, ok := cfg["type"].(string); ok && v != "" {
			body["type"] = v
		}
		if v, ok := cfg["components"].(*schema.Set); ok && v.Len() > 0 {
			components := make([]string, 0, v.Len())
			for _, c := range v.List() {
				components = append(components, c.(string))
			}
			body["components"] = components
		}
		if v, ok := cfg["opensearch_cluster_id"].(string); ok && v != "" {
			body["opensearchClusterId"] = v
		}
		if v, ok := cfg["username"].(string); ok && v != "" {
			body["username"] = v
		}
		if v, ok := cfg["kafka_cluster_id"].(string); ok && v != "" {
			body["kafkaClusterId"] = v
		}
		if v, ok := cfg["kafka_user_id"].(string); ok && v != "" {
			body["kafkaUserId"] = v
		}
		if v, ok := cfg["authen_mode"].(string); ok && v != "" {
			body["authenMode"] = strings.ToUpper(v)
		}
		// Send password whenever it is set. Disabling deletes the config row on the backend,
		// so re-enabling is a "first enable" that requires the full config (incl. password) —
		// gating on HasChange would omit an unchanged password and get rejected with 400.
		// Re-sending the same value on an ordinary update is idempotent.
		if v, ok := cfg["password"].(string); ok && v != "" {
			body["password"] = v
		}
	}

	request := vks.V1ClusterControllerApiV1ClustersClusterIdLoggingPatchOpts{
		Body: optional.NewInterface(body),
	}
	_, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdLoggingPatch(context.TODO(), d.Id(), &request)
	if CheckErrorResponse(httpResponse) {
		responseBody := GetResponseBody(httpResponse)
		errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
		oldLoggingConfig, _ := d.GetChange("logging_config")
		d.Set("logging_config", oldLoggingConfig)
		return errorResponse
	}

	// PATCH returns 202 Accepted; the cluster transitions through WAITING_UPDATE
	// before settling back to ACTIVE.
	if err := waitClusterActive(cli, d.Id(), d.Timeout(schema.TimeoutUpdate)); err != nil {
		return fmt.Errorf("error waiting for logging config update on cluster (%s): %s", d.Id(), err)
	}
	// No Read here: resourceClusterUpdate performs a single final resourceClusterRead after all
	// steps, so reading again would be redundant (Read is expensive: cluster + kubeconfig + node
	// group GETs). The end-wait above still leaves the cluster ACTIVE for that final Read.
	return nil
}

func getAutoHealingConfig(input []interface{}) *vks.ClusterAutoHealingConfigDto {
	if len(input) == 0 || input[0] == nil {
		return nil
	}
	cfg := input[0].(map[string]interface{})
	dto := &vks.ClusterAutoHealingConfigDto{
		EnableAutoHealing: cfg["enable_auto_healing"].(bool),
	}
	if v, ok := cfg["timeout_unhealthy"].(int); ok && v > 0 {
		dto.TimeoutUnhealthy = int32(v)
	}
	// Only set the active field; leave others empty ("") so omitempty excludes them from JSON.
	if v, ok := cfg["max_unhealthy"].(string); ok && v != "" {
		dto.MaxUnhealthy = v
	} else if v, ok := cfg["unhealthy_range"].(string); ok && v != "" {
		dto.UnhealthyRange = v
	}
	return dto
}

// getLoggingConfig builds the logging DTO from the logging_config block for the
// create request. Returns nil when the block is absent so loggingConfig is omitted
// from the request body entirely — clusters created without logging see an
// unchanged payload.
func getLoggingConfig(input []interface{}) *vks.ClusterLoggingConfigDto {
	if len(input) == 0 || input[0] == nil {
		return nil
	}
	cfg := input[0].(map[string]interface{})
	dto := &vks.ClusterLoggingConfigDto{
		Enabled: cfg["enabled"].(bool),
		Type_:   cfg["type"].(string),
	}
	if v, ok := cfg["components"].(*schema.Set); ok && v.Len() > 0 {
		for _, c := range v.List() {
			dto.Components = append(dto.Components, c.(string))
		}
	}
	if v, ok := cfg["opensearch_cluster_id"].(string); ok && v != "" {
		dto.OpensearchClusterId = v
	}
	if v, ok := cfg["username"].(string); ok && v != "" {
		dto.Username = v
	}
	if v, ok := cfg["password"].(string); ok && v != "" {
		dto.Password = v
	}
	if v, ok := cfg["kafka_cluster_id"].(string); ok && v != "" {
		dto.KafkaClusterId = v
	}
	if v, ok := cfg["kafka_user_id"].(string); ok && v != "" {
		dto.KafkaUserId = v
	}
	if v, ok := cfg["authen_mode"].(string); ok && v != "" {
		dto.AuthenMode = strings.ToUpper(v)
	}
	return dto
}

func updateCluster(d *schema.ResourceData, m interface{}) error {
	whiteListCIDRsInterface := d.Get("white_list_node_cidr").([]interface{})
	var whiteListCIDR []string
	for _, s := range whiteListCIDRsInterface {
		whiteListCIDR = append(whiteListCIDR, s.(string))
	}
	if len(whiteListCIDR) == 0 {
		return fmt.Errorf(`The argument "white_list_node_cidr" must not be empty.`)
	}
	updateCluster := vks.UpdateClusterDto{
		Version:                    d.Get("version").(string),
		WhitelistNodeCIDRs:         whiteListCIDR,
		EnabledLoadBalancerPlugin:  d.Get("enabled_load_balancer_plugin").(bool),
		EnabledBlockStoreCsiPlugin: d.Get("enabled_block_store_csi_plugin").(bool),
	}
	cli := m.(*client.Client)
	request := vks.V1ClusterControllerApiV1ClustersClusterIdPutOpts{
		Body: optional.NewInterface(updateCluster),
	}
	resp, httpResponse, err := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdPut(context.TODO(), d.Id(), &request)
	if CheckErrorResponse(httpResponse) {
		responseBody := GetResponseBody(httpResponse)
		errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
		oldVersion, _ := d.GetChange("version")
		oldWhiteListNodeCIDR, _ := d.GetChange("white_list_node_cidr")
		oldEnabledLoadBalancerPlugin, _ := d.GetChange("enabled_load_balancer_plugin")
		oldEnabledBlockStoreCsiPlugin, _ := d.GetChange("enabled_block_store_csi_plugin")
		d.Set("version", oldVersion)
		d.Set("white_list_node_cidr", oldWhiteListNodeCIDR)
		d.Set("enabled_load_balancer_plugin", oldEnabledLoadBalancerPlugin)
		d.Set("enabled_block_store_csi_plugin", oldEnabledBlockStoreCsiPlugin)
		return errorResponse
	}
	respJSON, _ := json.Marshal(resp)
	log.Printf("-------------------------------------\n")
	log.Printf("%s\n", string(respJSON))
	log.Printf("-------------------------------------\n")
	stateConf := &resource.StateChangeConf{
		Pending:    UPDATING,
		Target:     ACTIVE,
		Refresh:    resourceClusterStateRefreshFunc(cli, d.Id()),
		Timeout:    d.Timeout(schema.TimeoutUpdate),
		Delay:      10 * time.Second,
		MinTimeout: 1 * time.Second,
	}
	_, err = stateConf.WaitForState()
	if err != nil {
		return fmt.Errorf("Error waiting for instance (%s) to be created: %s", d.Id(), err)
	}
	return resourceClusterRead(d, m)
}

// nodeGroupMapsEqual compares two node-group value maps for equality field-by-field via
// FieldsEqual, instead of a single reflect.DeepEqual over the whole map — reflect.DeepEqual never
// matches two independently-constructed *schema.Set values (the "taint" field) even when their
// content is identical, so a whole-map DeepEqual would never short-circuit for any node group that
// carries a taint.
func nodeGroupMapsEqual(a, b map[string]interface{}) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok || !FieldsEqual(av, bv) {
			return false
		}
	}
	return true
}

// taintDtoSetsEqual compares two taint slices as sets (order-independent, key+value+effect dedup)
// instead of positionally — the inline node_group's taint is TypeList (see
// inlineNodeGroupTaintSchema in resrouce_cluster_node_group.go), so a plain reflect.DeepEqual would
// report a spurious change whenever the API returns taints in a different order than the config.
// Mirrors the checkSecurityGroupsSame/CheckListStringEqual pattern already used for security_groups.
//
// The raw-length check below (before deduping) matters because the server guarantees no two
// taints on the same node group share a key+effect pair, so `b` (sourced from server state) is
// always duplicate-free; without this check, a config-side typo that duplicates a taint entry
// could reduce to the same deduped set size as `b` and be misreported as "no change".
func taintDtoSetsEqual(a, b []vks.NodeGroupTaintDto) bool {
	if len(a) != len(b) {
		return false
	}
	toSet := func(taints []vks.NodeGroupTaintDto) map[string]bool {
		set := make(map[string]bool, len(taints))
		for _, t := range taints {
			set[t.Key+"\x00"+t.Value+"\x00"+t.Effect] = true
		}
		return set
	}
	setA, setB := toSet(a), toSet(b)
	if len(setA) != len(setB) {
		return false
	}
	for k := range setA {
		if !setB[k] {
			return false
		}
	}
	return true
}

// taintDtoSlicesEqualPositionally compares two taint slices element-by-element in order.
func taintDtoSlicesEqualPositionally(a, b []vks.NodeGroupTaintDto) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// resourceClusterCustomizeDiff suppresses spurious plan diffs for the inline node_group's taint
// when the only difference from prior state is ORDER. taint is TypeList (see
// inlineNodeGroupTaintSchema), so Terraform's own diff is positional — if the API returns taints
// in a different order than the config declares them, plan would otherwise show a diff every time
// even though nothing meaningfully changed. changeNodeGroup's taintDtoSetsEqual check already
// prevents sending an unnecessary PATCH at apply time; this does the equivalent at plan time via
// d.Clear so the preview doesn't nag either. A genuine content change (not just reordering) is left
// untouched and still shows normally.
//
// Pairs old/new node groups by raw slice index, assuming the list itself stays positionally
// aligned between old and new — safe today because "node_group" is ForceNew: true, so any
// structural change to the node_group list (add/remove/reorder a whole node group) forces a full
// resource replacement rather than reaching this in-place diff path. If node_group's ForceNew is
// ever relaxed, this index-based pairing would need to switch to matching by a stable identity
// (e.g. node_group_id) instead.
func resourceClusterCustomizeDiff(ctx context.Context, d *schema.ResourceDiff, m interface{}) error {
	if d.Id() == "" {
		if err := validateNetworkTypeForCreate(d.Get("network_type").(string)); err != nil {
			return err
		}
	}

	oldRaw, newRaw := d.GetChange("node_group")
	oldNodeGroups, _ := oldRaw.([]interface{})
	newNodeGroups, _ := newRaw.([]interface{})

	n := len(oldNodeGroups)
	if len(newNodeGroups) > n {
		n = len(newNodeGroups)
	}
	for idx := 0; idx < n; idx++ {
		var oldTaintsInput, newTaintsInput []interface{}
		if idx < len(oldNodeGroups) {
			if ng, ok := oldNodeGroups[idx].(map[string]interface{}); ok {
				oldTaintsInput, _ = ng["taint"].([]interface{})
			}
		}
		if idx < len(newNodeGroups) {
			if ng, ok := newNodeGroups[idx].(map[string]interface{}); ok {
				newTaintsInput, _ = ng["taint"].([]interface{})
			}
		}
		oldTaints := getTaints(oldTaintsInput)
		newTaints := getTaints(newTaintsInput)
		if len(oldTaints) != len(newTaints) {
			continue
		}
		if taintDtoSetsEqual(oldTaints, newTaints) && !taintDtoSlicesEqualPositionally(oldTaints, newTaints) {
			if err := d.Clear(fmt.Sprintf("node_group.%d.taint", idx)); err != nil {
				return err
			}
		}
	}

	// Cluster-level secondary_subnets is backend-owned since issue 30917: the Create Cluster API
	// auto-selects it for CILIUM_NATIVE_ROUTING and ignores any client value. On an existing resource,
	// suppress any plan diff for a stale user-configured value so it never fights the auto-selected value
	// read back into state. Guard on a non-empty Id so a fresh create still shows "known after apply".
	if d.Id() != "" {
		if err := d.Clear("secondary_subnets"); err != nil {
			return err
		}
	}
	return nil
}

func changeNodeGroup(d *schema.ResourceData, m interface{}) error {
	cli := m.(*client.Client)
	nodeGroups := d.Get("node_group").([]interface{})
	oldNodeGroupSch, _ := d.GetChange("node_group")
	oldNodeGroups := oldNodeGroupSch.([]interface{})
	for i, ng := range nodeGroups {
		if nodeGroupMapsEqual(ng.(map[string]interface{}), oldNodeGroups[i].(map[string]interface{})) {
			continue
		}
		nodeGroup := ng.(map[string]interface{})
		securityGroupsRequest := nodeGroup["security_groups"].([]interface{})
		var securityGroups []string
		for _, s := range securityGroupsRequest {
			securityGroups = append(securityGroups, s.(string))
		}
		if securityGroups == nil {
			securityGroups = make([]string, 0)
		}
		upgradeConfig := getUpgradeConfig(nodeGroup["upgrade_config"].([]interface{}))
		oldNodeGroup := oldNodeGroups[i].(map[string]interface{})

		autoScaleConfig := getAutoScaleConfig(nodeGroup["auto_scale_config"].([]interface{}))
		var numNodes *int32 = nil
		if int32(oldNodeGroup["num_nodes"].(int)) != int32(nodeGroup["num_nodes"].(int)) {
			num := int32(nodeGroup["num_nodes"].(int))
			numNodes = &num
		}
		var tains []vks.NodeGroupTaintDto
		if taintsInput, ok := nodeGroup["taint"].([]interface{}); ok {
			tains = getTaints(taintsInput)
		}
		var oldTaints []vks.NodeGroupTaintDto
		if oldTaintsInput, ok := oldNodeGroup["taint"].([]interface{}); ok {
			oldTaints = getTaints(oldTaintsInput)
		}
		taintChanged := !taintDtoSetsEqual(tains, oldTaints)
		labels := getLabels(nodeGroup["labels"].(map[string]interface{}))

		autoScaleChanged := !reflect.DeepEqual(nodeGroup["auto_scale_config"], oldNodeGroup["auto_scale_config"])
		putFieldsChanged := !reflect.DeepEqual(nodeGroup["security_groups"], oldNodeGroup["security_groups"]) ||
			autoScaleChanged ||
			int32(oldNodeGroup["num_nodes"].(int)) != int32(nodeGroup["num_nodes"].(int)) ||
			!reflect.DeepEqual(nodeGroup["upgrade_config"], oldNodeGroup["upgrade_config"])

		if putFieldsChanged {
			body := buildNodeGroupUpdateBody(autoScaleChanged, autoScaleConfig, numNodes, &upgradeConfig, securityGroups)
			requestPutOpts := vks.V1NodeGroupControllerApiV1ClustersClusterIdNodeGroupsNodeGroupIdPutOpts{
				Body: optional.NewInterface(body),
			}
			resp, httpResponse, _ := cli.VksClient.V1NodeGroupControllerApi.V1ClustersClusterIdNodeGroupsNodeGroupIdPut(context.TODO(), d.Id(), nodeGroup["node_group_id"].(string), &requestPutOpts)
			if CheckErrorResponse(httpResponse) {
				d.Set("node_group", oldNodeGroupSch)
				responseBody := GetResponseBody(httpResponse)
				return fmt.Errorf("request fail with errMsg: %s", responseBody)
			}
			respJSON, _ := json.Marshal(resp)
			log.Printf("-------------------------------------\n")
			log.Printf("%s\n", string(respJSON))
			log.Printf("-------------------------------------\n")

			stateConf := &resource.StateChangeConf{
				Pending:    UPDATING,
				Target:     ACTIVE,
				Refresh:    resourceClusterNodeGroupStateRefreshFunc(cli, d.Id(), nodeGroup["node_group_id"].(string)),
				Timeout:    180 * time.Minute,
				Delay:      10 * time.Second,
				MinTimeout: 1 * time.Second,
			}
			_, err := stateConf.WaitForState()
			if err != nil {
				return fmt.Errorf("error waiting for update cluster node group (%s) %s", resp.Id, err)
			}
		}

		if !reflect.DeepEqual(nodeGroup["labels"], oldNodeGroup["labels"]) ||
			taintChanged ||
			!reflect.DeepEqual(nodeGroup["tags"], oldNodeGroup["tags"]) {
			tags := getLabels(nodeGroup["tags"].(map[string]interface{}))
			patchRequest := vks.PatchNodeGroupMetadataDto{
				Labels: &labels,
				Taints: &tains,
				Tags:   &tags,
			}
			patchOpts := vks.V1NodeGroupControllerApiV1ClustersClusterIdNodeGroupsNodeGroupIdMetadataPatchOpts{
				Body: optional.NewInterface(patchRequest),
			}
			_, httpResponse, _ := cli.VksClient.V1NodeGroupControllerApi.V1ClustersClusterIdNodeGroupsNodeGroupIdMetadataPatch(context.TODO(), d.Id(), nodeGroup["node_group_id"].(string), &patchOpts)
			if CheckErrorResponse(httpResponse) {
				d.Set("node_group", oldNodeGroupSch)
				responseBody := GetResponseBody(httpResponse)
				return fmt.Errorf("request fail with errMsg: %s", responseBody)
			}

			stateConf := &resource.StateChangeConf{
				Pending:    UPDATING,
				Target:     ACTIVE,
				Refresh:    resourceClusterNodeGroupStateRefreshFunc(cli, d.Id(), nodeGroup["node_group_id"].(string)),
				Timeout:    180 * time.Minute,
				Delay:      10 * time.Second,
				MinTimeout: 1 * time.Second,
			}
			_, err := stateConf.WaitForState()
			if err != nil {
				return fmt.Errorf("error waiting for update cluster node group metadata (%s) %s", nodeGroup["node_group_id"].(string), err)
			}
		}
	}
	return resourceClusterRead(d, m)
}

// deleteRemainingNodeGroups removes any node groups still attached to the cluster before the
// cluster itself is deleted. The backend now rejects cluster delete while node groups remain
// attached; this covers node groups declared via the inline `node_group` block (which has no
// separate Terraform resource, so nothing else forces them to be deleted first) as well as any
// orphaned node groups not tracked by Terraform state.
func deleteRemainingNodeGroups(cli *client.Client, clusterId string, timeout time.Duration) error {
	resp, httpResponse, _ := cli.VksClient.V1NodeGroupControllerApi.V1ClustersClusterIdNodeGroupsGet(context.TODO(), clusterId, nil)
	if httpResponse == nil || httpResponse.StatusCode != http.StatusOK {
		log.Printf("[WARN] could not list node groups for cluster %s before delete, skipping pre-delete cleanup", clusterId)
		return nil
	}
	for _, nodeGroup := range resp.Items {
		log.Printf("[INFO] deleting node group %s attached to cluster %s before cluster delete", nodeGroup.Id, clusterId)
		if err := deleteNodeGroupAndWait(cli, clusterId, nodeGroup.Id, timeout); err != nil {
			return fmt.Errorf("failed to delete node group %s before deleting cluster %s: %s", nodeGroup.Id, clusterId, err)
		}
	}
	return nil
}

func resourceClusterDelete(d *schema.ResourceData, m interface{}) error {
	cli := m.(*client.Client)

	if err := deleteRemainingNodeGroups(cli, d.Id(), d.Timeout(schema.TimeoutCreate)); err != nil {
		return err
	}

	resp, httpResponse, err := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdDelete(context.TODO(), d.Id(), nil)
	if CheckErrorResponse(httpResponse) {
		responseBody := GetResponseBody(httpResponse)
		errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
		return errorResponse
	}
	respJSON, _ := json.Marshal(resp)
	log.Printf("-------------------------------------\n")
	log.Printf("%s\n", string(respJSON))
	log.Printf("-------------------------------------\n")
	stateConf := &resource.StateChangeConf{
		Pending:    DELETING,
		Target:     DELETED,
		Refresh:    resourceClusterDeleteStateRefreshFunc(cli, d.Id()),
		Timeout:    d.Timeout(schema.TimeoutCreate),
		Delay:      10 * time.Second,
		MinTimeout: 1 * time.Second,
	}
	_, err = stateConf.WaitForState()
	if err != nil {
		return fmt.Errorf("Error waiting for instance (%s) to be created: %s", d.Id(), err)
	}
	d.SetId("")
	return nil
}

func resourceClusterDeleteStateRefreshFunc(cli *client.Client, clusterId string) resource.StateRefreshFunc {
	return func() (interface{}, string, error) {
		resp, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdGet(context.TODO(), clusterId, nil)
		if httpResponse.StatusCode != http.StatusOK {
			if httpResponse.StatusCode == http.StatusNotFound {
				return vks.ClusterDto{Status: "DELETED"}, "DELETED", nil
			} else {
				return nil, "", fmt.Errorf("Error describing instance: %s", GetResponseBody(httpResponse))
			}
		}
		respJSON, _ := json.Marshal(resp)
		log.Printf("-------------------------------------\n")
		log.Printf("%s\n", string(respJSON))
		log.Printf("-------------------------------------\n")
		return resp, resp.Status, nil
	}
}

func getAuToUpgradeConfig(input []interface{}) (*vks.AutoUpgradeConfigDto, error) {
	if len(input) == 0 {
		return nil, nil
	}
	autoUpgradeConfig, ok := input[0].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("Both 'time' and 'weekdays' fields are required and cannot be empty.")
	}
	return &vks.AutoUpgradeConfigDto{
		Weekdays: autoUpgradeConfig["weekdays"].(string),
		Time:     autoUpgradeConfig["time"].(string),
	}, nil
}

func getListSubnetIds(input []interface{}) ([]string, error) {
	listSubnetIds := make([]string, len(input))

	for i, v := range input {
		str, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("Subnet ID at index %d is not a string", i)
		}
		listSubnetIds[i] = str
	}

	return listSubnetIds, nil
}

//func resourceClusterMigrateState(
//	v int, is *terraform.InstanceState, meta interface{}) (*terraform.InstanceState, error) {
//	if is.Empty() {
//		log.Println("[DEBUG] Empty InstanceState; nothing to migrate.")
//		return is, nil
//	}
//	switch v {
//	case 1:
//		log.Println("[INFO] Found Cluster State v1 in legacy migration function; returning as non-op")
//		cli := meta.(*client.Client)
//		resp, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdGet(context.TODO(), clusterID, nil)
//		if CheckErrorResponse(httpResponse) {
//			responseBody := GetResponseBody(httpResponse)
//			errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
//			return is, errorResponse
//		}
//		is.Set("enable_endpoint", resp.EnablePrivateCluster)
//		return is, nil
//	default:
//		return is, fmt.Errorf("Unexpected schema version: %d", v)
//	}
//}

func resourceClusterStateUpgradeV0(ctx context.Context, rawState map[string]interface{}, meta interface{}) (map[string]interface{}, error) {
	log.Printf("resourceClusterStateUpgradeV0\n")
	cli := meta.(*client.Client)
	id, ok := rawState["id"].(string)
	if !ok {
		return nil, fmt.Errorf("id is missing or not a string")
	}
	resp, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdGet(context.TODO(), id, nil)
	if CheckErrorResponse(httpResponse) {
		responseBody := GetResponseBody(httpResponse)
		errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
		return rawState, errorResponse
	}
	respJSON, _ := json.Marshal(resp)
	log.Printf("-------------------------------------\n")
	log.Printf("%s\n", string(respJSON))
	log.Printf("-------------------------------------\n")
	rawState["enable_service_endpoint"] = resp.EnableServiceEndpoint
	return rawState, nil
}

func resourceNodeGroupForClusterStateRefreshFunc(cli *client.Client, clusterID string) resource.StateRefreshFunc {
	return func() (interface{}, string, error) {
		resp, httpResponse, _ := cli.VksClient.V1NodeGroupControllerApi.V1ClustersClusterIdNodeGroupsGet(context.TODO(), clusterID, nil)
		if httpResponse.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("Error : %s", GetResponseBody(httpResponse))
		}
		respJSON, _ := json.Marshal(resp)
		log.Printf("-------------------------------------\n")
		log.Printf("%s\n", string(respJSON))
		log.Printf("-------------------------------------\n")
		clusterNodeGroups := resp.Items
		var status string
		for _, clusterNodeGroup := range clusterNodeGroups {
			status = clusterNodeGroup.Status
			if clusterNodeGroup.Status != "ACTIVE" {
				break
			}
		}
		return clusterNodeGroups, status, nil
	}
}

func getCreateNodeGroupRequestForCluster(nodeGroup map[string]interface{}) (vks.CreateNodeGroupDto, error) {
	var tains []vks.NodeGroupTaintDto
	if taintsInput, ok := nodeGroup["taint"].([]interface{}); ok {
		tains = getTaints(taintsInput)
	}
	secondarySubnets, errSecondarySubnets := getSecondarySubnets(nodeGroup["secondary_subnets"].([]interface{}))
	if errSecondarySubnets != nil {
		return vks.CreateNodeGroupDto{}, errSecondarySubnets
	}
	return vks.CreateNodeGroupDto{
		Name:                    nodeGroup["name"].(string),
		NumNodes:                int32(nodeGroup["num_nodes"].(int)),
		Os:                      nodeGroup["os"].(string),
		FlavorId:                nodeGroup["flavor_id"].(string),
		DiskSize:                int32(nodeGroup["disk_size"].(int)),
		DiskType:                nodeGroup["disk_type"].(string),
		EnablePrivateNodes:      nodeGroup["enable_private_nodes"].(bool),
		SshKeyId:                nodeGroup["ssh_key_id"].(string),
		Labels:                  getLabels(nodeGroup["labels"].(map[string]interface{})),
		Taints:                  tains,
		Tags:                    getLabels(nodeGroup["tags"].(map[string]interface{})),
		SecurityGroups:          getSecurityGroups(nodeGroup["security_groups"].([]interface{})),
		UpgradeConfig:           getUpgradeConfig(nodeGroup["upgrade_config"].([]interface{})),
		AutoScaleConfig:         getAutoScaleConfig(nodeGroup["auto_scale_config"].([]interface{})),
		EnabledEncryptionVolume: nodeGroup["enabled_encryption_volume"].(bool),
		SecondarySubnets:        secondarySubnets,
		SubnetId:                nodeGroup["subnet_id"].(string),
	}, nil
}

func resourceContainerClusterResourceV1() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"name": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"config": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: true,
			},
			"version": {
				Type:     schema.TypeString,
				Optional: true,
				DefaultFunc: func() (interface{}, error) {
					return fetchByKey("k8s_version")
				},
			},
			"white_list_node_cidr": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"enable_private_cluster": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				DefaultFunc: func() (interface{}, error) {
					return false, nil
				},
			},
			"network_type": {
				Type:     schema.TypeString,
				Optional: true,
				Default:  "TIGERA",
				ForceNew: true,
			},
			"vpc_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"subnet_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"cidr": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"enabled_load_balancer_plugin": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				Default:  true,
			},
			"enabled_block_store_csi_plugin": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				Default:  true,
			},
			"node_group": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				ForceNew: true,
				Elem: &schema.Resource{
					Schema: MergeSchemas(
						schemaNodeGroup,
						map[string]*schema.Schema{
							"node_group_id": {
								Type:     schema.TypeString,
								Computed: true,
							},
							// Overrides schemaNodeGroup["taint"] (TypeSet) — see inlineNodeGroupTaintSchema.
							// Without this, this frozen historical schema would silently track whatever
							// schemaNodeGroup["taint"]'s current type is (schemaNodeGroup is a shared,
							// mutable package var), instead of the List-shaped taint this StateUpgrader
							// actually needs to decode pre-existing raw state correctly.
							"taint": inlineNodeGroupTaintSchema,
						}),
				},
			},
		},
	}
}

func resourceClusterStateUpgradeV1(ctx context.Context, rawState map[string]interface{}, meta interface{}) (map[string]interface{}, error) {
	log.Printf("resourceClusterStateUpgradeV0\n")
	cli := meta.(*client.Client)
	id, ok := rawState["id"].(string)
	if !ok {
		return nil, fmt.Errorf("id is missing or not a string")
	}
	resp, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdGet(context.TODO(), id, nil)
	if CheckErrorResponse(httpResponse) {
		responseBody := GetResponseBody(httpResponse)
		errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
		return rawState, errorResponse
	}
	respJSON, _ := json.Marshal(resp)
	log.Printf("-------------------------------------\n")
	log.Printf("%s\n", string(respJSON))
	log.Printf("-------------------------------------\n")
	if resp.NetworkType == "CILIUM_NATIVE_ROUTING" {
		rawState["secondary_subnets"] = resp.SecondarySubnets
		rawState["node_netmask_size"] = resp.NodeNetmaskSize
	} else {
		rawState["node_netmask_size"] = 25
	}
	return rawState, nil
}

func resourceContainerClusterResourceV2() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"name": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"config": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: true,
			},
			"version": {
				Type:     schema.TypeString,
				Optional: true,
				DefaultFunc: func() (interface{}, error) {
					return fetchByKey("k8s_version")
				},
			},
			"white_list_node_cidr": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"enable_private_cluster": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				DefaultFunc: func() (interface{}, error) {
					return false, nil
				},
			},
			"network_type": {
				Type:     schema.TypeString,
				Optional: true,
				Default:  "TIGERA",
				ForceNew: true,
			},
			"vpc_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"subnet_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"cidr": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"enabled_load_balancer_plugin": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				Default:  true,
			},
			"enabled_block_store_csi_plugin": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				Default:  true,
			},
			"node_group": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				ForceNew: true,
				Elem: &schema.Resource{
					Schema: MergeSchemas(
						schemaNodeGroup,
						map[string]*schema.Schema{
							"node_group_id": {
								Type:     schema.TypeString,
								Computed: true,
							},
							// Overrides schemaNodeGroup["taint"] (TypeSet) — see inlineNodeGroupTaintSchema.
							// Without this, this frozen historical schema would silently track whatever
							// schemaNodeGroup["taint"]'s current type is (schemaNodeGroup is a shared,
							// mutable package var), instead of the List-shaped taint this StateUpgrader
							// actually needs to decode pre-existing raw state correctly.
							"taint": inlineNodeGroupTaintSchema,
						}),
				},
			},
			"enable_service_endpoint": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				DefaultFunc: func() (interface{}, error) {
					return true, nil
				},
			},
		},
	}
}

func checkSecondarySubnetsSame(d *schema.ResourceData, secondarySubnetResponse []string) bool {
	secondarySubnetsRequest, ok := d.GetOk("secondary_subnets")
	var secondarySubnets []string
	if ok {
		for _, s := range secondarySubnetsRequest.([]interface{}) {
			secondarySubnets = append(secondarySubnets, s.(string))
		}
	}
	var secondarySubnetsCluster []string
	for _, secondarySubnet := range secondarySubnetResponse {
		secondarySubnetsCluster = append(secondarySubnetsCluster, secondarySubnet)
	}
	return CheckListStringEqual(secondarySubnets, secondarySubnetsCluster)
}

func resourceClusterStateUpgradeV2(ctx context.Context, rawState map[string]interface{}, meta interface{}) (map[string]interface{}, error) {
	log.Printf("resourceClusterStateUpgradeV2\n")
	cli := meta.(*client.Client)
	id, ok := rawState["id"].(string)
	if !ok {
		return nil, fmt.Errorf("id is missing or not a string")
	}
	resp, httpResponse, _ := cli.VksClient.V1ClusterControllerApi.V1ClustersClusterIdGet(context.TODO(), id, nil)
	if CheckErrorResponse(httpResponse) {
		responseBody := GetResponseBody(httpResponse)
		errorResponse := fmt.Errorf("request fail with errMsg : %s", responseBody)
		return rawState, errorResponse
	}
	respJSON, _ := json.Marshal(resp)
	log.Printf("-------------------------------------\n")
	log.Printf("%s\n", string(respJSON))
	log.Printf("-------------------------------------\n")
	if resp.AutoUpgradeConfig != nil {
		autoUpgradeConfig := map[string]interface{}{
			"weekdays": resp.AutoUpgradeConfig.Weekdays,
			"time":     resp.AutoUpgradeConfig.Time,
		}
		rawState["auto_upgrade_config"] = []interface{}{autoUpgradeConfig}
	}
	azStrategy := resp.AzStrategy
	if azStrategy == "" {
		azStrategy = "SINGLE"
	}
	rawState["az_strategy"] = azStrategy
	return rawState, nil
}

func resourceContainerClusterResourceV3() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"name": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"config": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: true,
			},
			"version": {
				Type:     schema.TypeString,
				Optional: true,
				DefaultFunc: func() (interface{}, error) {
					return fetchByKey("k8s_version")
				},
			},
			"white_list_node_cidr": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"enable_private_cluster": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				DefaultFunc: func() (interface{}, error) {
					return false, nil
				},
			},
			"network_type": {
				Type:     schema.TypeString,
				Optional: true,
				Default:  "TIGERA",
				ForceNew: true,
			},
			"vpc_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"subnet_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"cidr": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"enabled_load_balancer_plugin": {
				Type:     schema.TypeBool,
				Optional: true,
				Default:  true,
			},
			"enabled_block_store_csi_plugin": {
				Type:     schema.TypeBool,
				Optional: true,
				Default:  true,
			},
			"node_group": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				ForceNew: true,
				Elem: &schema.Resource{
					Schema: MergeSchemas(
						schemaNodeGroup,
						map[string]*schema.Schema{
							"node_group_id": {
								Type:     schema.TypeString,
								Computed: true,
							},
							// Overrides schemaNodeGroup["taint"] (TypeSet) — see inlineNodeGroupTaintSchema.
							// Without this, this frozen historical schema would silently track whatever
							// schemaNodeGroup["taint"]'s current type is (schemaNodeGroup is a shared,
							// mutable package var), instead of the List-shaped taint this StateUpgrader
							// actually needs to decode pre-existing raw state correctly.
							"taint": inlineNodeGroupTaintSchema,
						}),
				},
			},
			"enable_service_endpoint": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				DefaultFunc: func() (interface{}, error) {
					return true, nil
				},
			},
			"auto_upgrade_config": {
				Type:     schema.TypeList,
				MaxItems: 1,
				Optional: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"weekdays": {
							Type:     schema.TypeString,
							Required: true,
						},
						"time": {
							Type:     schema.TypeString,
							Required: true,
						},
					},
				},
			},
		},
	}
}
